package domain_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/secondary/crypto"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/contracts"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/secondary"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging/logtest"
	"pgregory.net/rapid"
)

// memObjectStore serves one stored blob and honours MatchETag the way S3 does.
type memObjectStore struct {
	blob  []byte
	etag  string
	reads int
}

func (s *memObjectStore) InitiateMultipartUpload(context.Context, string, string) (string, error) {
	return "", errors.New("unused")
}

func (s *memObjectStore) UploadPart(context.Context, string, string, int, []byte) (string, error) {
	return "", errors.New("unused")
}

func (s *memObjectStore) CompleteMultipartUpload(context.Context, string, string, []contracts.CompletedPart) error {
	return errors.New("unused")
}

func (s *memObjectStore) AbortMultipartUpload(context.Context, string, string) error {
	return errors.New("unused")
}

func (s *memObjectStore) GetObject(_ context.Context, _ string, opts contracts.GetObjectOptions) (io.ReadCloser, contracts.StoredObjectInfo, error) {
	if opts.MatchETag != "" && opts.MatchETag != s.etag {
		return nil, contracts.StoredObjectInfo{}, errors.New("precondition failed")
	}
	s.reads++
	return io.NopCloser(bytes.NewReader(s.blob)), contracts.StoredObjectInfo{Size: int64(len(s.blob)), ETag: s.etag}, nil
}

// memUploadState returns one completed session for every file ID.
type memUploadState struct{ session contracts.FileUploadSession }

func (m *memUploadState) CreateSession(context.Context, contracts.FileUploadSession) error {
	return errors.New("unused")
}

func (m *memUploadState) GetSessionByID(context.Context, string) (*contracts.FileUploadSession, error) {
	return nil, errors.New("unused")
}

func (m *memUploadState) GetSessionByFileID(context.Context, string) (*contracts.FileUploadSession, error) {
	s := m.session
	return &s, nil
}

func (m *memUploadState) AddCompletedPart(context.Context, string, contracts.CompletedPart) ([]contracts.CompletedPart, error) {
	return nil, errors.New("unused")
}

func (m *memUploadState) CompleteSession(context.Context, string) error { return errors.New("unused") }

func (m *memUploadState) DeleteSession(context.Context, string) error { return errors.New("unused") }

func (m *memUploadState) DeleteExpiredSessions(context.Context, time.Time) ([]contracts.FileUploadSession, error) {
	return nil, errors.New("unused")
}

// TestDownloadFile_AllOrNothing_Property checks, with the real AES-GCM adapter,
// that for any mutation of a stored file (truncation at or inside a frame,
// appended frame, flipped byte, reordered or dropped frame) DownloadFile either
// delivers exactly the original plaintext or fails before handing back any
// stream, so no plaintext byte reaches the caller.
func TestDownloadFile_AllOrNothing_Property(t *testing.T) {
	const fileID = "file-prop"
	enc := crypto.NewFileEncryptionAdapter(nil)
	key := bytes.Repeat([]byte{7}, 32)

	rapid.Check(t, func(rt *rapid.T) {
		chunks := rapid.SliceOfN(rapid.SliceOfN(rapid.Byte(), 1, 64), 1, 5).Draw(rt, "chunks")
		total := len(chunks)

		frames := make([][]byte, 0, total)
		var plaintext []byte
		for i, c := range chunks {
			f, err := enc.EncryptChunk(context.Background(), c, key, secondary.ChunkMeta{FileID: fileID, ChunkIndex: i + 1, TotalChunks: total})
			if err != nil {
				rt.Fatalf("encrypt: %v", err)
			}
			frames = append(frames, f)
			plaintext = append(plaintext, c...)
		}
		original := bytes.Join(frames, nil)

		blob := append([]byte(nil), original...)
		switch rapid.IntRange(0, 5).Draw(rt, "mutation") {
		case 0: // intact
		case 1: // truncate anywhere, including at a frame boundary
			blob = blob[:rapid.IntRange(0, len(blob)-1).Draw(rt, "cut")]
		case 2: // flip one bit
			i := rapid.IntRange(0, len(blob)-1).Draw(rt, "flipAt")
			blob[i] ^= 1 << rapid.IntRange(0, 7).Draw(rt, "bit")
		case 3: // append a genuine-looking extra frame
			extra, _ := enc.EncryptChunk(context.Background(), []byte("extra"), key, secondary.ChunkMeta{FileID: fileID, ChunkIndex: total + 1, TotalChunks: total})
			blob = append(blob, extra...)
		case 4: // reorder two frames
			if total < 2 {
				return
			}
			i := rapid.IntRange(0, total-1).Draw(rt, "i")
			j := rapid.IntRange(0, total-1).Filter(func(j int) bool { return j != i }).Draw(rt, "j")
			swapped := append([][]byte(nil), frames...)
			swapped[i], swapped[j] = swapped[j], swapped[i]
			blob = bytes.Join(swapped, nil)
		case 5: // drop a frame
			d := rapid.IntRange(0, total-1).Draw(rt, "drop")
			kept := append(append([][]byte(nil), frames[:d]...), frames[d+1:]...)
			blob = bytes.Join(kept, nil)
		}

		store := &memObjectStore{blob: blob, etag: "v1"}
		state := &memUploadState{session: contracts.FileUploadSession{FileID: fileID, TotalChunks: total, TotalSize: int64(len(plaintext))}}
		svc := domain.NewFileService(enc, store, state, logtest.NewNoop(), 1<<20)

		resp, err := svc.DownloadFile(context.Background(), contracts.DownloadFileRequest{FileID: fileID, Key: key})
		if !bytes.Equal(blob, original) {
			if err == nil {
				got, _ := io.ReadAll(resp.Data)
				rt.Fatalf("mutated file was accepted; %d plaintext bytes released", len(got))
			}
			if resp != nil {
				rt.Fatalf("mutated file returned a response alongside error %v", err)
			}
			if store.reads != 1 {
				rt.Fatalf("streaming read started for a mutated file (reads=%d)", store.reads)
			}
			return
		}
		if err != nil {
			rt.Fatalf("intact file rejected: %v", err)
		}
		got, err := io.ReadAll(resp.Data)
		_ = resp.Data.Close()
		if err != nil {
			rt.Fatalf("intact stream failed: %v", err)
		}
		if !bytes.Equal(got, plaintext) {
			rt.Fatalf("intact file round-trip mismatch")
		}
	})
}
