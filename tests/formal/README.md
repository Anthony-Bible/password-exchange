# Formal proofs of the encryption code

Machine-checked Lean 4 proofs about how password-exchange encrypts messages and
file chunks. Terms (model, sync commit, ideal AEAD, break variant, stream
prefix, …) are defined in [CONTEXT.md](CONTEXT.md).

**What this is, in one paragraph.** Each **model** in `lean/PasswordExchange/`
is a hand-written Lean copy of a piece of Go (or JS) behaviour. Lean proves
theorems about the model, assuming AES-256-GCM behaves as an **ideal AEAD
(symbolic)**. It does not prove AES or GCM, the Go standard library, or the Go
code itself. The link from model to code is (1) a line-by-line check recorded as
a **sync commit** and (2) Go **differential tests** that check the Go code
produces the same bytes as the model on every deterministic part.

## Running

```bash
tests/formal/run.sh             # build, sorry/axiom gates, vectors, drift warnings
tests/formal/run.sh --breaks    # also build every break variant
tests/formal/run.sh --vectors   # regenerate vectors/vectors.json from the model
FORMAL_HOST=beast tests/formal/run.sh   # same, docker over SSH on beast

cd app && go test -run TestFormal \
  ./internal/domains/message/adapters/secondary/crypto/ \
  ./internal/domains/encryption/domain/
```

Lean 4.36.0, no Mathlib, built from `Containerfile` (podman locally, docker on
beast). `run.sh` fails on any of:

1. `sorry`, `sorryAx`, `admit`, a line-leading `axiom`, `native_decide`,
   `bv_decide`, `implemented_by` or `extern` anywhere in the proof sources or
   breaks;
2. a build error;
3. any headline theorem in `Audit.lean` depending on an axiom other than
   `propext`, `Classical.choice`, `Quot.sound` (this also catches what the grep
   misses, such as `private axiom`);
4. `vectors/vectors.json` differing from what the model computes now;
5. with `--breaks`: a break variant that does not build, or whose
   counterexample depends on an axiom outside the same three.

`lean/.lake/` (build output) is git-ignored.

It prints a WARN (not a failure) when a covered file changed after its sync
commit.

### Every gate has been seen to fail

| Gate | How it was broken | Result |
|---|---|---|
| sorry grep | appended `example : 1 = 2 := by sorry` | `FAIL: escape hatch found` |
| axiom audit | `private axiom cheat2 : False` used to prove `u32be_injective` (not matched by the grep) | `FAIL: disallowed axioms: PasswordExchange.cheat2` |
| break axiom audit | `private axiom cheat : False` used to prove break (a)'s counterexample | `FAIL: break a_aad_variable_width.lean uses disallowed axioms: PasswordExchange.BreakA.cheat` |
| drift WARN | pointed the `FileAAD.lean` row at 8f181adc | `WARN: …file_encryption.go changed since sync commit 8f181adc …` listing ff5e56f1 |
| vectors | edited one hex digit in `vectors.json` | `FAIL: vectors/vectors.json is stale` |
| `aad_injective` | break (a) | counterexample proved |
| `truncate_rejected` | break (b) | counterexample proved |
| `splice_rejected` | break (c) | counterexample proved |
| Go AAD | swapped idx/total in `chunkAAD` | `TestFormal_ChunkAAD_*` fail |
| Go AAD | dropped fileID from `chunkAAD` | `TestFormal_ChunkAAD_*`, `TestFormal_FileScheme_Property` fail |
| Go count check | disabled the end-of-stream count check | `TestFormal_FileScheme_Property` fails |
| Go wire format | `StdEncoding` instead of `URLEncoding` in `Encrypt` | `TestFormal_MessageScheme_Property` fails |

## What is proved

All of these are in `Audit.lean` (31 theorems, axioms limited to the standard three).

**Encodings** (`Bytes.lean`, `FileAAD.lean`, `FileFrame.lean`, `Base64.lean`)

| Theorem | Statement |
|---|---|
| `u32be_roundtrip`, `u32be_injective` | 4-byte big-endian encoding round-trips and is injective below 2^32 |
| `aad_injective` | `u32be i ‖ u32be t ‖ f` determines `(i, t, f)` when `i, t < 2^32` |
| `aad_fileID_injective` | different file IDs give different AADs, whatever idx/total |
| `aad_wraps` | without the bound it is false: `aad 1 1 [] = aad (2^32+1) 1 []` |
| `chunkAAD_injective` | the checked `chunkAAD` (only `1 ≤ idx ≤ total < 2^32`) determines `(idx, total, fileID)` with no side conditions |
| `chunkAAD_rejects_wrap` | the position `aad_wraps` collides is refused |
| `frames_roundtrip`, `frames_prefix` | concatenated length-prefixed frames parse back uniquely |
| `b64_roundtrip` | base64url decode ∘ encode = id |
| `b64_malleable` | decode is not injective: `QQ==`, `QR==`, `Q\rQ==` all decode to `A` |

**Message scheme** (`MessageScheme.lean`, models `encryption/domain/service.go` + the decode in `message_service.go`)

| Theorem | Statement |
|---|---|
| `msg_roundtrip` | decrypt(encrypt(m)) returns base64url(m), which decodes to m |
| `msg_key_len_rejected` | key length ≠ 32 → `ErrInvalidKeyLength` on both sides |
| `msg_short_rejected` | decoded wire < 12 bytes → `ErrInvalidCiphertext` |
| `msg_only_genuine_accepted` | success implies the decoded wire is `nonce ‖ Seal(key, nonce, m, [])` |
| `msg_tamper_rejected` | contrapositive: bytes that are not such a seal are rejected |

**Browser E2E scheme** (`E2E.lean`, models `templates/assets/js/e2e-encrypt.js`)

| Theorem | Statement |
|---|---|
| `e2e_roundtrip` | decrypt(encrypt(m)) = m |
| `e2e_only_genuine_accepted` | success implies the first two `.`-parts are a genuine IV and seal |
| `e2e_trailing_parts_ignored` | anything after a second `.` is ignored (finding 7) |

**File scheme** (`FileScheme.lean`, models `DecryptFileStream` / `EncryptChunk` in `crypto/file_encryption.go`)

| Theorem | Statement |
|---|---|
| `file_roundtrip` | the honest upload decrypts to the concatenated chunks |
| `stream_output_is_prefix` | on **any** input, the bytes written are the plaintexts of genuine, in-order frames for chunks 1..j of this file; on success j = total and all input is consumed |
| `truncate_rejected` | a genuine file cut at any byte is rejected |
| `extend_rejected` | a genuine file with anything appended is rejected |
| `reorder_rejected` | a frame at a position other than its sealed index is rejected, even when frames come from several re-uploads |
| `reorder_rejected_encrypted` | the same for frames `EncryptChunk` produced, with no bound on the position assumed: the code's precondition supplies it |
| `encryptChunk_out_of_range`, `encryptChunk_ok` | encryption refuses positions outside `1 ≤ idx ≤ total < 2^32`; every frame it returns is a genuine seal for an in-range position |
| `decrypt_rejects_wrapping_total` | a total ≥ 2^32 writes nothing and fails before any frame is read |
| `splice_rejected` | a frame sealed for another file ID is rejected anywhere |
| `parse_rejects_zero_length`, `_overlong`, `_oversize` | the parser-hardening checks reject before any AEAD call |
| `file_key_len_rejected` | key length ≠ 32 rejected (for an in-range total) |
| `decryptLoop_fuel_irrelevant` | the model's termination fuel does not affect results |

**Non-vacuity** (`AEAD.lean`, `NonVacuity.lean`): `toyAEAD` is a concrete
instance of `IdealAEAD`, so the assumption is satisfiable, and
`toy_file_roundtrip` / `toy_msg_roundtrip` run the theorems on it.

**Break variants** (`breaks/`, each must build):

- (a) `a_aad_variable_width.lean`: decimal idx/total → chunk 1 of 11 and chunk 11 of 1 share an AAD.
- (b) `b_no_count_check.lean`: no count check → the first frame of a genuine 2-chunk file is accepted alone.
- (c) `c_aad_without_fileid.lean`: no fileID in the AAD → a frame from another file is accepted.

## What is assumed

- **Ideal AEAD (symbolic)** (`AEAD.lean`): `Open` succeeds exactly on what
  `Seal` produced for the same key, nonce and AAD; seals do not collide across
  messages or AADs; the tag is ≥ 16 bytes. Real AES-256-GCM meets this only up to
  a forgery probability of about 2^-128 per attempt (paper argument, not
  mechanized).
- **Nonce uniqueness.** The theorems take nonces as inputs. That random 96-bit
  nonces do not repeat under one key is argued on paper: each message key and each
  file key is fresh, and a file has at most ~2^32 chunks, so the collision
  probability is negligible. Not mechanized.
- **`1 ≤ idx ≤ total < 2^32`** for `aad_injective` and `reorder_rejected`.
  The code now enforces it (finding 4): `chunkAAD` refuses anything else, and
  `encryptChunk`/`decryptStream` model that check, so `reorder_rejected_encrypted`
  needs no such assumption. `InitiateUpload` also caps uploads at
  `MaxUploadChunks` (10,000) chunks; that cap is not modelled.
- **The models are faithful.** Checked by reading at the sync commit and, for
  the deterministic parts, by the differential tests.

## What is NOT proved

- Confidentiality (IND-CPA) of anything; that needs probability theory.
- AES, GCM, `crypto/rand`, Go's `encoding/base64`, WebCrypto.
- That the Go code equals the model. The AEAD calls are linked only through the
  abstraction; the deterministic parts are linked by differential tests, not
  proof.
- Key handling, storage, logging, transport, authentication, the slackbot.
- Dead code: `parseFrames` in `file_encryption.go` is not modelled.
- Negative Go ints: `idx`/`total` are `Nat` in the model. Go refuses negatives
  through the same comparisons (`1 <= idx`, `idx <= total`, `total >= 0`), which
  the Go tests cover.

## Sync table

`sync.tsv` is the machine-readable source; `run.sh` warns when a covered file
has commits after its sync commit.

| Model | Covered file | Sync commit |
|---|---|---|
| `MessageScheme.lean` | `app/internal/domains/encryption/domain/service.go` | e4765450 |
| `MessageScheme.lean` | `app/internal/domains/message/domain/message_service.go` | e4765450 |
| `Base64.lean` | `app/internal/domains/encryption/domain/service.go` | e4765450 |
| `FileAAD.lean` | `app/internal/domains/message/adapters/secondary/crypto/file_encryption.go` | d5136a30 |
| `FileFrame.lean` | `app/internal/domains/message/adapters/secondary/crypto/file_encryption.go` | d5136a30 |
| `FileScheme.lean` | `app/internal/domains/message/adapters/secondary/crypto/file_encryption.go` | d5136a30 |
| `FileScheme.lean` | `app/internal/domains/message/domain/file_service.go` | e4765450 |
| `E2E.lean` | `app/templates/assets/js/e2e-encrypt.js` | e4765450 |

When you change a covered file: re-read the model against it, fix the model and
proofs if needed, run `run.sh --vectors` if an encoding changed, and update the
row's commit.

## Findings

Found while building the models. None was fixed in the PR that added them;
fixes since are noted on each item.

1. **Tracked privately** as a GitHub security advisory; details are withheld
   until it is fixed. Not something Lean can speak to.
2. **Streaming decrypt releases plaintext before the file is verified.**
   `DecryptFileStream` writes each chunk as soon as it authenticates; a later
   failure does not recall earlier chunks, and `file_service.go` pipes them to the
   client. `stream_output_is_prefix` states exactly what can leak: genuine chunks
   1..j in order, never forged or reordered content. A truncated or tampered file
   can still be delivered partially.
3. **`FILE_ENCRYPTION.md` is stale.** It describes `parseFrames` (dead code)
   and an in-memory key store; keys now live in `upload_sessions.encryption_key`.
4. **No bound on idx/total before the `uint32` cast** (`chunkAAD`). `aad_wraps`
   shows chunk `2^32+1` and chunk `1` share an AAD, and the Go vectors confirm
   `chunkAAD` wraps the same way. Whether an upload can reach 2^32 chunks
   depends on the configurable size limit and chunk size; that is unproven (read
   only, not exercised). The code relies on configuration, not on a check.
   **Fixed (#599):** `chunkAAD` now refuses positions outside
   `1 ≤ idx ≤ total < 2^32` (modelled as `InRange`; `aad_wraps` stays as the
   reason), and `InitiateUpload` rejects uploads needing more than 10,000 chunks.
5. **int64 overflow in the chunk count** (`file_service.go:73`):
   `(TotalSize + ChunkSize - 1) / ChunkSize` with a client-supplied
   `ChunkSize = MaxInt64` overflows. Exercised: `TotalSize=10,
   ChunkSize=MaxInt64` creates a session with `TotalChunks = 0` and no error
   (should be 1). **Fixed (#599):** the count is now `(TotalSize-1)/ChunkSize + 1`.
6. **base64 wire malleability** (`b64_malleable`): Go's non-strict
   `URLEncoding.DecodeString` accepts several strings for one ciphertext. Harmless
   for confidentiality and integrity; matters only if ciphertext strings are ever
   compared or deduplicated.
7. **JS E2E decode is lax.** `split('.')` ignores parts after the second
   (`e2e_trailing_parts_ignored`), and there is no IV length check before
   WebCrypto.
