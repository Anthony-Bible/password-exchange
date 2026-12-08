# Encrypted Chunked File Upload

This document describes how chunked file uploads are encrypted, stored, and
decrypted, along with the key lifecycle, security properties, and operational
caveats of the design.

## Overview

Files are uploaded in chunks, each sealed locally with **AES-256-GCM** before
being stored as a part of an S3-compatible multipart upload. Each chunk binds
its file ID, one-based index, and total chunk count as **additional
authenticated data (AAD)**, so reordered, truncated, relocated, or tampered
ciphertext fails authentication on decrypt.

Encryption and decryption happen **in-process** in the web/file service. The
shared encryption gRPC service is used only as an ID/key oracle (`GenerateID`,
`GenerateKey`) — chunk bytes never round-trip to it. Upload session state is
persisted via the database gRPC service in the `file_upload_sessions` table, and
downloads use a two-pass verify-then-stream flow so tampered or truncated files
never release partial plaintext.

Key source files:

- `app/internal/domains/message/adapters/secondary/crypto/file_encryption.go` — local AES-256-GCM `EncryptChunk` / `DecryptFileStream` + length-prefixed framing
- `app/internal/domains/message/domain/file_service.go` — upload, two-pass verify-then-stream download, abort, and expired-session cleanup orchestration
- `app/internal/domains/message/adapters/secondary/s3/object_storage.go` — S3 multipart upload and ETag-pinned `GetObject` adapter
- `app/internal/domains/message/adapters/secondary/grpc_clients/upload_state.go` — gRPC-backed durable upload-session adapter (`UploadStateGRPCAdapter`), wired by `buildUploadStateAdapter` in `app/cmd/web/forms.go` (with `app/internal/domains/message/adapters/secondary/memory/upload_state.go` retained only as a fallback when no storage client is configured)
- `app/internal/domains/storage/adapters/primary/grpc/upload_session.go`, `app/internal/domains/storage/adapters/secondary/postgres/upload_session.go`, `app/internal/domains/storage/adapters/secondary/mysql/upload_session.go` — database-service persistence in the `file_upload_sessions` table
- `app/internal/domains/message/adapters/primary/api/file_handlers.go` — REST endpoints under `/api/v1/files`
- `app/templates/home.html`, `app/templates/decryption.html`, `app/templates/file-download.html`, `app/templates/assets/js/file-upload.js` — browser upload/download and URL-fragment key handling

## Upload — sealing the vault

```mermaid
sequenceDiagram
    autonumber
    actor C as Client
    participant W as Web / FileService
    participant E as EncryptionSvc (gRPC)
    participant D as DatabaseSvc (gRPC / DB)
    participant S as ObjectStore (S3)

    Note over C,S: Initiate
    C->>W: POST /api/v1/files/initiate {filename, contentType, totalSize, chunkSize, messageID}
    W->>E: GenerateID() ×2 (fileID, sessionID)
    W->>E: GenerateKey(32)
    E-->>W: 32-byte AES-256 key
    W->>S: InitiateMultipartUpload(fileID, contentType)
    S-->>W: uploadID
    W->>D: CreateSession(session with encryption_key, status=active, 24h expires_at)
    W-->>C: 201 {fileID, sessionID, encodedKey}

    Note over C,S: Per chunk (repeat)
    loop each chunk
        C->>W: POST /api/v1/files/:fileID/chunks {sessionID, chunkIndex, totalChunks, data}
        rect rgb(235, 245, 255)
        Note right of W: EncryptChunk — LOCAL, in-process
        W->>W: nonce ← 12 random bytes (crypto/rand)
        W->>W: aad ← chunkIndex‖totalChunks‖fileID
        W->>W: sealed ← AES-256-GCM.Seal(nonce, data, aad)
        W->>W: frame ← [uint32 len][nonce][ct+tag]
        end
        W->>S: UploadPart(fileID, uploadID, chunkIndex, frame)
        S-->>W: ETag
        W->>D: AddCompletedPart(sessionID, {PartNumber, ETag})
        W-->>C: 200 {fileID, chunkIndex, done: false}
    end

    Note over C,S: Finalize (when chunks 1..totalChunks are present)
    W->>S: CompleteMultipartUpload(ordered parts)
    W->>D: CompleteSession(sessionID) → status='complete', encryption_key=NULL
    W-->>C: 200 {fileID, chunkIndex, done: true}
```

Once the upload completes, the browser embeds `fileID` and `encodedKey` in the
share link's URL fragment (never in a query string or path segment sent to the
server):

- **Combined message + file link** (`app/templates/home.html`):
  `/decrypt/:uuid#...&fid=<fileID>&fk=<encodedKey>` (sharing the fragment with
  `key=<e2eKey>` when client-side message E2E encryption is also enabled), read
  by `extractCombinedFileParams` in `app/templates/assets/js/file-upload.js` on
  `app/templates/decryption.html`.
- **Standalone file link** (`buildFileShareURL` in
  `app/templates/assets/js/file-upload.js`): `/files/:fileID#k=<encodedKey>`,
  served by `app/templates/file-download.html` and read by
  `extractFileDownloadParams`.

## Download — verify, then stream

```mermaid
sequenceDiagram
    autonumber
    actor R as Recipient (Browser)
    participant W as Web / FileService
    participant D as DatabaseSvc (gRPC / DB)
    participant S as ObjectStore (S3)

    Note over R: Opens share link (#...&fid=&fk= or #k=); fragment stays in browser
    R->>W: GET /api/v1/files/:fileID with header X-File-Key: <encodedKey>
    W->>D: GetSessionByFileID(fileID)
    D-->>W: metadata {filename, content_type, total_size, total_chunks} (encryption_key is NULL)

    Note over W,S: Pass 1 — Verify whole file before releasing any plaintext
    W->>S: GetObject(fileID, {})
    S-->>W: stream + {Size, ETag}
    rect rgb(235, 245, 255)
    Note right of W: DecryptFileStream(..., io.Discard) — LOCAL
    W->>W: check stored Size ≤ maxEncryptedSize; set MaxFrameSize
    loop each frame (1..TotalChunks)
        W->>W: read uint32 len; check 0 < len ≤ MaxFrameSize and chunkCount ≤ TotalChunks
        W->>W: aad ← chunkCount‖TotalChunks‖fileID
        W->>W: AES-256-GCM.Open(nonce, ct, aad) → io.Discard
    end
    W->>W: assert chunkCount == TotalChunks at EOF
    end
    alt Pass 1 fails (wrong key, tamper, missing/extra/truncated chunk, or storage read error)
        W-->>R: JSON error (400 validation_failed or 500 internal_error) — 0 plaintext bytes sent
    else Pass 1 succeeds
        Note over W,S: Pass 2 — Re-read pinned to Pass 1 ETag and stream
        W->>S: GetObject(fileID, {MatchETag: ETag}) [If-Match + eager Stat]
        S-->>W: verified object stream
        W-->>R: 200 OK + Content-Type + Content-Disposition
        loop each frame via io.Pipe
            W->>W: DecryptFileStream(..., decryptedWriter)
            W-->>R: decrypted chunk bytes
        end
    end
```

### Streaming behavior and failure handling

`FileService.DownloadFile` delivers decrypted bytes using a **two-pass
verify-then-stream** pipeline backed by `DecryptFileStream`:

1. **Pass 1 (verify into `io.Discard`)**: `DownloadFile` fetches the object from
   storage, checks the total stored size against `addEncryptedStoredOverhead` (or
   `maxFileSize`), and runs `DecryptFileStream(ctx, reader, io.Discard, req.Key,
   fileMeta)` across the entire stream. Because every frame's GCM tag and the
   final `chunkCount == meta.TotalChunks` completeness check must succeed before
   `DownloadFile` returns a stream, **a tampered, missing, extra, reordered, or
   truncated chunk — including the final chunk — returns a JSON error before any
   HTTP `200` headers or plaintext bytes are sent**. `classifyDecryptError` maps
   storage I/O failures (`ErrCiphertextReadFailed`) to `ErrObjectStorageFailed`
   (HTTP `500`), context errors to cancellation/timeout (`408` on
   `context.DeadlineExceeded`), and framing, authentication, or chunk-count errors
   to `ErrFileDecryptionFailed` (`400 validation_failed`).
2. **Pass 2 (ETag-pinned stream through `io.Pipe`)**: After Pass 1 succeeds,
   `DownloadFile` calls `GetObject` a second time with
   `contracts.GetObjectOptions{MatchETag: info.ETag}` (`S3Adapter.GetObject`
   sends `If-Match` via `SetMatchETag` and forces the request with `Stat()`). If
   the object changed between passes (failed `If-Match`, size mismatch, or ETag
   mismatch), it fails with `ErrObjectStorageFailed` before headers are sent.
   Otherwise, `FileAPIHandler.DownloadFile` writes status `200`, `Content-Type`,
   and `Content-Disposition: attachment; filename="..."` and streams plaintext
   from `DecryptFileStream` through an `io.Pipe` (with a context-cancellation
   goroutine closing the pipe write end if the client disconnects).

**What a client receives if a failure occurs mid-stream (Pass 2):** If an S3
read error or client disconnect interrupts Pass 2 after status `200` headers have
already been sent, `FileAPIHandler.DownloadFile` logs the error and panics with
`http.ErrAbortHandler` to signal `net/http` to abort the connection rather
than finishing with a clean EOF. In the web UI, `fetchAndSaveFile`
(`app/templates/assets/js/file-upload.js`) reads the entire `fetch()` stream
before assembling a `Blob` and triggering the browser download, so an aborted
stream surfaces as an error instead of saving a partial file.

**Memory vs. I/O trade-off:** Because `DecryptFileStream` parses and authenticates
one frame at a time rather than buffering the entire file in memory, per-download
memory stays bounded by `FileMeta.MaxFrameSize` (set from `session.TotalSize`
plus per-frame AEAD overhead via `addEncryptedPayloadOverhead`, because
`ChunkSize` is not persisted per session; `FileEncryptionAdapter.DecryptFile`
remains only as a small buffer-backed wrapper over `DecryptFileStream` used in
tests). The trade-off for keeping downloads bounded in memory and all-or-nothing
is reading and decrypting each stored object twice per download.

## Frame format + what each field defends

```mermaid
flowchart TB
    subgraph FRAME["One frame = one chunk (frames concatenated → 1 S3 object)"]
        direction LR
        L["uint32 BE<br/>length"] --> N["12-byte<br/>nonce"] --> CT["ciphertext + 16-byte GCM tag"]
    end

    subgraph AAD["AAD bound into every chunk (authenticated, not encrypted)"]
        direction LR
        IDX["chunkIndex<br/>(uint32 BE)"] --- TOT["totalChunks<br/>(uint32 BE)"] --- FID["fileID<br/>(variable)"]
    end

    L -. "0 < len ≤ MaxFrameSize,<br/>min nonce+tag, EOF checks" .-> P["Parser hardening"]
    N -. "fresh per chunk → no GCM nonce reuse" .-> CONF["Confidentiality"]
    CT -. "tag verify → tamper detection" .-> INT["Per-chunk integrity"]
    IDX -. "reorder → AAD mismatch" .-> RO["Anti-reorder"]
    TOT -. "drop/append → count + AAD fail" .-> TR["Anti-truncation"]
    FID -. "splice A→B → AAD fail" .-> RL["Anti-relocation"]
```

The on-disk layout per chunk:

```
 ┌──────────┬──────────────┬───────────────────────────────┐
 │ uint32   │  12-byte     │  ciphertext + 16-byte GCM tag  │
 │ BE length│  nonce       │                                │
 └──────────┴──────────────┴───────────────────────────────┘
 └───────────────── one frame, one chunk ───────────────────┘
   frames are simply concatenated → stored as one S3 object
```

The AAD is constructed by `chunkAAD` as fixed-width `chunkIndex ‖ totalChunks`
(each a big-endian `uint32`) followed by the variable-length `fileID`, so the
encoding is unambiguous and both the encrypt and decrypt sides reconstruct
identical bytes. The AAD is authenticated, not encrypted: tampering with
position, count, or file identity causes GCM tag verification to fail.

## Why it's secure

| Property | Mechanism | What it stops |
|---|---|---|
| **Confidentiality** | AES-256-GCM, 32-byte key | Anyone reading the S3 object (or the storage provider) sees only ciphertext |
| **Per-chunk integrity** | 16-byte GCM auth tag on every frame | Bit-flipping / tampering — `gcm.Open` fails in Pass 1 and returns JSON error before any plaintext is sent |
| **Anti-reorder** | `chunkIndex` (1-based) bound as AAD | Swapping chunk 3 and 7 → AAD mismatch → auth failure |
| **Anti-truncation / padding** | `totalChunks` in AAD **+** streaming `chunkCount > meta.TotalChunks` per frame and `chunkCount != meta.TotalChunks` at EOF in `DecryptFileStream` | Dropping or appending chunks fails both the streaming count check and AAD auth |
| **Anti-relocation** | `fileID` bound as AAD | Splicing a chunk from file A into file B fails auth |
| **All-or-nothing delivery** | Two-pass verify-then-stream (`io.Discard` pass + ETag `If-Match` pinned stream pass) in `FileService.DownloadFile` | Prevents partial plaintext release when a later chunk fails verification or is truncated |
| **Nonce safety** | Fresh 12-byte CSPRNG nonce per chunk (`crypto/rand`) | GCM nonce reuse, which catastrophically breaks GCM |
| **Parser hardening** | Streaming frame-length checks in `DecryptFileStream` (`size == 0`, `size > maxFrameSize`, `int` overflow guard, `< nonce+tag` body minimum, `io.ErrUnexpectedEOF`) | `uint32`→`int` overflow, oversized allocations, and malformed/truncated framing |

### Formal verification

Machine-checked Lean 4 models of the file framing, AAD encoding, and
single-pass `EncryptChunk`/`DecryptFileStream` logic (assuming an ideal symbolic
AEAD) live under [tests/formal/README.md](tests/formal/README.md) — specifically
`tests/formal/lean/PasswordExchange/FileFrame.lean`,
`tests/formal/lean/PasswordExchange/FileAAD.lean`, and
`tests/formal/lean/PasswordExchange/FileScheme.lean` — and are linked to the Go
code by differential tests in
`app/internal/domains/message/adapters/secondary/crypto/file_encryption_formal_test.go`.

See [tests/formal/README.md](tests/formal/README.md) for the exact list of
proved invariants, assumptions, and what is **not** proved (including
confidentiality/IND-CPA, AES-GCM and Go standard library correctness, exact
Go-to-model equivalence, and key handling, storage, logging, or transport). Note
that `FileScheme.lean` models single-pass `DecryptFileStream`, while the
two-pass verify-then-stream layer in `FileService.DownloadFile` is covered by the
Rapid property tests in
`app/internal/domains/message/domain/file_service_download_property_test.go`.

## Key lifecycle and security model at a glance

### Key lifecycle

1. **During upload:** `FileService.InitiateUpload` calls `GenerateKey(32)` and
   stores the 32-byte key in the `file_upload_sessions.encryption_key` database
   column (Postgres or MySQL via the database gRPC service) while the session
   has `status = 'active'` and a 24-hour TTL (`fileUploadSessionTTL`). The API
   handler returns it once in the `201` response as `encodedKey` (base64url).
2. **When it is removed:**
   - **On upload completion:** Once all chunks `1..totalChunks` are uploaded and
     the multipart upload is finalized, `CompleteSession` /
     `CompleteUploadSession` (`postgres/upload_session.go`,
     `mysql/upload_session.go`) sets `status = 'complete'` and
     `encryption_key = NULL`.
   - **On explicit abort:** `FileService.AbortUpload` aborts the S3 multipart
     upload and calls `DeleteSession` to remove the session row.
   - **On expiry:** `FileService.UploadChunk` rejects expired incomplete
     sessions with `ErrUploadSessionExpired` (HTTP `410 Gone`), and an hourly
     background janitor (`FileService.RunSessionCleanup` →
     `FileService.CleanupExpiredSessions` → `DeleteExpiredSessions`, started in
     `app/cmd/web/forms.go`) deletes expired incomplete session rows (removing
     their keys) and best-effort aborts dangling S3 multipart uploads.
3. **After upload completes:** No copy of the encryption key remains on the
   server or in the database. The key lives **only in the share link** URL
   fragment (`#...&fid=<fileID>&fk=<encodedKey>` on message-attached links, or
   `/files/:fileID#k=<encodedKey>` on standalone file links) and must be
   supplied by the client in the `X-File-Key` request header to download.

```mermaid
flowchart LR
    K["AES-256 key<br/>GenerateKey(32)"]:::good
    K --> SEAL["Seal in-process<br/>(no per-chunk round-trip)"]:::good
    SEAL --> STORE[("S3: ciphertext only")]:::good
    K -. "active upload only" .-> DB["DB: file_upload_sessions.encryption_key<br/>(24h TTL, hourly cleanup)"]:::warn
    DB -. "cleared on CompleteSession" .-> CLR["encryption_key = NULL<br/>(key only in share URL fragment)"]:::good
    CLR -. "download request" .-> HDR["X-File-Key header<br/>(never in URL query/path)"]:::good
    STORE --> VER["Pass 1: Verify all frames<br/>(DecryptFileStream → io.Discard)"]:::good
    VER --> STR["Pass 2: Stream ETag-pinned<br/>(io.Pipe, bounded by MaxFrameSize)"]:::good
    K -. "upload & download" .-> SRV["Server sees plaintext chunks,<br/>X-File-Key & decrypted stream"]:::warn

    classDef good fill:#dcfce7,stroke:#16a34a,color:#000;
    classDef warn fill:#fef9c3,stroke:#ca8a04,color:#000;
```

Green marks the cryptographic core and key-clearing guarantees; yellow marks the
operational edges where the design is server-mediated rather than client-side
end-to-end encrypted.

## Operational caveats

These are not breaks in the AES-256-GCM core — they are edges in the
surrounding secrecy and operational model worth tracking:

1. **Server-side encryption and decryption (not client-side E2E for files).**
   Unlike client-side E2E text messages, files are encrypted and decrypted on the
   server: plaintext chunks cross the web service during upload, and `X-File-Key`
   plus decrypted bytes cross the web service during download. Anyone with web
   process memory access during an active request sees that file's plaintext and
   key.
2. **Key is persisted in the database while an upload is active.** While an
   upload session is `active` (up to the 24h `fileUploadSessionTTL` if
   abandoned before the hourly `RunSessionCleanup` sweep),
   `file_upload_sessions.encryption_key` stores the 32-byte key in Postgres/MySQL
   and passes it over gRPC between the web and database services. On completion
   (`CompleteSession`), `encryption_key` is set to `NULL` and only the share
   link retains the key.
3. **Key transport via URL fragment and `X-File-Key`.** Share links place the
   file key in the URL fragment (`#...&fid=<fileID>&fk=<encodedKey>` or
   `#k=<encodedKey>`) so browsers do not send it in navigation requests or
   `Referer` headers, and JS passes it via the `X-File-Key` header (never in a
   query parameter). Anyone who obtains the share link can download the file; if
   the sender enables email notifications in `app/templates/home.html`, the full
   `shareUrl` (including its fragment) is posted to `/api/v1/messages/:id/notify`
   so the recipient's email contains a working link.
4. **Completed files and metadata rows do not expire automatically.** Completed
   rows in `file_upload_sessions` (with `encryption_key = NULL`) and their
   assembled S3 objects are retained indefinitely so finalized files remain
   downloadable.
5. **Two-pass download I/O and per-frame memory bound.** Verify-then-stream reads
   and decrypts every object twice per download (using `If-Match` ETag pinning on
   Pass 2). Per-frame allocation in `DecryptFileStream` is capped by
   `FileMeta.MaxFrameSize`, which `FileService.DownloadFile` sets from
   `session.TotalSize` plus AEAD overhead because `ChunkSize` is not persisted
   per session.
6. **In-memory adapter is a fallback only.** Production wiring in
   `app/cmd/web/forms.go` (`buildUploadStateAdapter`) uses
   `UploadStateGRPCAdapter` backed by the database service, so upload sessions
   are shared across pods/replicas. `MemoryUploadStateAdapter` is used only as a
   fallback when `storageClient` is `nil`.
