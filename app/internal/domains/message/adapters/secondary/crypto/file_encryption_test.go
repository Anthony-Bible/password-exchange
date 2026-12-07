package crypto

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/secondary"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

// stubKeySource provides GenerateID/GenerateKey delegation and satisfies the
// shared EncryptionServicePort interface. Encrypt/Decrypt are unused by the
// local adapter and must never be called.
type stubKeySource struct {
	generateIDFn  func(ctx context.Context) (string, error)
	generateKeyFn func(ctx context.Context, length int32) ([]byte, error)
}

func (s *stubKeySource) GenerateKey(ctx context.Context, length int32) ([]byte, error) {
	return s.generateKeyFn(ctx, length)
}

func (s *stubKeySource) GenerateID(ctx context.Context) (string, error) {
	return s.generateIDFn(ctx)
}

func (s *stubKeySource) Encrypt(context.Context, []string, []byte) ([]string, error) {
	panic("Encrypt must not be called by the local file-encryption adapter")
}

func (s *stubKeySource) Decrypt(context.Context, []string, []byte) ([]string, error) {
	panic("Decrypt must not be called by the local file-encryption adapter")
}

func (s *stubKeySource) HealthCheck(context.Context) error { return nil }

func newTestKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	return key
}

// encryptAll runs each chunk through EncryptChunk and concatenates the frames
// the way object storage multipart completion would.
func encryptAll(t *testing.T, a *FileEncryptionAdapter, key []byte, fileID string, chunks [][]byte) []byte {
	t.Helper()
	total := len(chunks)
	var blob []byte
	for i, chunk := range chunks {
		meta := secondary.ChunkMeta{FileID: fileID, ChunkIndex: i + 1, TotalChunks: total}
		frame, err := a.EncryptChunk(context.Background(), chunk, key, meta)
		require.NoError(t, err)
		blob = append(blob, frame...)
	}
	return blob
}

func TestEncryptChunk_DecryptFile_RoundTrip(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"
	chunks := [][]byte{[]byte("hello "), []byte("brave "), []byte("world")}

	blob := encryptAll(t, a, key, fileID, chunks)

	plaintext, err := a.DecryptFile(context.Background(), blob, key, secondary.FileMeta{FileID: fileID, TotalChunks: len(chunks)})
	require.NoError(t, err)
	assert.Equal(t, []byte("hello brave world"), plaintext)
}

func TestDecryptFileStream_RoundTrip(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"
	chunks := [][]byte{[]byte("hello "), []byte("brave "), []byte("world")}
	blob := encryptAll(t, a, key, fileID, chunks)

	var out bytes.Buffer
	err := a.DecryptFileStream(context.Background(), bytes.NewReader(blob), &out, key, secondary.FileMeta{FileID: fileID, TotalChunks: len(chunks), MaxFrameSize: 1024})
	require.NoError(t, err)
	assert.Equal(t, []byte("hello brave world"), out.Bytes())
}

func TestEncryptChunk_NoDoubleEncoding(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	data := []byte("0123456789")
	meta := secondary.ChunkMeta{FileID: "f", ChunkIndex: 1, TotalChunks: 1}

	frame, err := a.EncryptChunk(context.Background(), data, key, meta)
	require.NoError(t, err)

	// Frame = uint32 length prefix + nonce(12) + ciphertext(len(data)) + tag(16).
	// Overhead is exactly 4+12+16 = 32 bytes regardless of content; no base64 bloat.
	declared := binary.BigEndian.Uint32(frame[:4])
	assert.Equal(t, len(frame)-4, int(declared))
	assert.Equal(t, len(data)+32, len(frame))
}

func TestDecryptFile_RejectsReorderedChunks(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"

	c1, err := a.EncryptChunk(context.Background(), []byte("AAAA"), key, secondary.ChunkMeta{FileID: fileID, ChunkIndex: 1, TotalChunks: 2})
	require.NoError(t, err)
	c2, err := a.EncryptChunk(context.Background(), []byte("BBBB"), key, secondary.ChunkMeta{FileID: fileID, ChunkIndex: 2, TotalChunks: 2})
	require.NoError(t, err)

	// Swap the two frames: each authenticates alone, but the bound index no
	// longer matches its position, so decrypt must fail.
	swapped := append(append([]byte{}, c2...), c1...)
	_, err = a.DecryptFile(context.Background(), swapped, key, secondary.FileMeta{FileID: fileID, TotalChunks: 2})
	assert.Error(t, err)
}

func TestDecryptFile_RejectsTruncation(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"
	chunks := [][]byte{[]byte("AAAA"), []byte("BBBB"), []byte("CCCC")}

	blob := encryptAll(t, a, key, fileID, chunks)
	// Drop the final frame by trimming to the first two frames' bytes.
	firstTwo := encryptAll(t, a, key, fileID, chunks[:2])
	truncated := blob[:len(firstTwo)]

	_, err := a.DecryptFile(context.Background(), truncated, key, secondary.FileMeta{FileID: fileID, TotalChunks: 3})
	assert.Error(t, err)
}

func TestDecryptFile_RejectsWrongFile(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	chunks := [][]byte{[]byte("secret")}

	blob := encryptAll(t, a, key, "file-one", chunks)

	// Same bytes, different FileID in the decrypt metadata -> AAD mismatch.
	_, err := a.DecryptFile(context.Background(), blob, key, secondary.FileMeta{FileID: "file-two", TotalChunks: 1})
	assert.Error(t, err)
}

func TestDecryptFile_RejectsTamperedCiphertext(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"

	blob := encryptAll(t, a, key, fileID, [][]byte{[]byte("hello world")})
	// Flip a byte inside the ciphertext (after the 4-byte length + 12-byte nonce).
	tampered := append([]byte{}, blob...)
	tampered[4+12] ^= 0xFF
	_, err := a.DecryptFile(context.Background(), tampered, key, secondary.FileMeta{FileID: fileID, TotalChunks: 1})
	assert.Error(t, err)
}

func TestEncryptChunk_RejectsBadKeyLength(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	_, err := a.EncryptChunk(context.Background(), []byte("data"), []byte("short"), secondary.ChunkMeta{FileID: "f", ChunkIndex: 1, TotalChunks: 1})
	assert.Error(t, err)
}

func TestDecryptFile_RejectsMalformedFraming(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	// A length prefix that claims more bytes than are present.
	bad := make([]byte, 4)
	binary.BigEndian.PutUint32(bad, 1000)
	_, err := a.DecryptFile(context.Background(), bad, key, secondary.FileMeta{FileID: "f", TotalChunks: 1})
	assert.Error(t, err)
}

func TestDecryptFile_RejectsOversizedFrameLength(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()

	// A length prefix declaring far more bytes than follow it must be rejected
	// without panicking, including on platforms where int(uint32) could go
	// negative.
	blob := make([]byte, 4+8)
	binary.BigEndian.PutUint32(blob[:4], 0xFFFFFFFF)
	_, err := a.DecryptFile(context.Background(), blob, key, secondary.FileMeta{FileID: "f", TotalChunks: 1})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrMalformedCiphertext)
}

func TestDecryptFileStream_RejectsFrameOverConfiguredMax(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"
	blob := encryptAll(t, a, key, fileID, [][]byte{bytes.Repeat([]byte("a"), 64)})

	var out bytes.Buffer
	err := a.DecryptFileStream(context.Background(), bytes.NewReader(blob), &out, key, secondary.FileMeta{FileID: fileID, TotalChunks: 1, MaxFrameSize: 16})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrMalformedCiphertext)
}

func TestDecryptFile_HonorsMaxFrameSize(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	fileID := "file-abc"
	blob := encryptAll(t, a, key, fileID, [][]byte{bytes.Repeat([]byte("a"), 64)})

	_, err := a.DecryptFile(context.Background(), blob, key, secondary.FileMeta{FileID: fileID, TotalChunks: 1, MaxFrameSize: 16})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrMalformedCiphertext)
}

func TestDecryptFile_RejectsZeroLengthFrame(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()

	blob := make([]byte, 4)
	binary.BigEndian.PutUint32(blob[:4], 0)
	_, err := a.DecryptFile(context.Background(), blob, key, secondary.FileMeta{FileID: "f", TotalChunks: 1})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrMalformedCiphertext)
}

func TestGenerateID_And_GenerateKey_Delegate(t *testing.T) {
	t.Parallel()
	expectedErr := errors.New("boom")
	source := &stubKeySource{
		generateIDFn: func(ctx context.Context) (string, error) { return "file-123", nil },
		generateKeyFn: func(ctx context.Context, length int32) ([]byte, error) {
			assert.Equal(t, int32(32), length)
			return nil, expectedErr
		},
	}
	a := NewFileEncryptionAdapter(source)

	id, err := a.GenerateID(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "file-123", id)

	key, err := a.GenerateKey(context.Background(), 32)
	assert.Nil(t, key)
	assert.ErrorIs(t, err, expectedErr)
}

func TestAdapterSatisfiesPort(t *testing.T) {
	t.Parallel()
	var _ secondary.FileEncryptionServicePort = NewFileEncryptionAdapter(nil)
}

// Guard: an empty blob with zero expected chunks decrypts to empty output.
func TestDecryptFile_EmptyWithZeroChunks(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	out, err := a.DecryptFile(context.Background(), []byte{}, key, secondary.FileMeta{FileID: "f", TotalChunks: 0})
	require.NoError(t, err)
	assert.True(t, bytes.Equal(out, []byte{}) || len(out) == 0)
}

// wideInt converts a 64-bit value to int at run time; callers skip on 32-bit
// builds first. A constant conversion would not compile there.
func wideInt(v int64) int { return int(v) }

// skipOn32Bit skips tests whose inputs only fit in a 64-bit int.
func skipOn32Bit(t testing.TB) {
	if strconv.IntSize < 64 {
		t.Skip("needs a 64-bit int to express out-of-range chunk positions")
	}
}

// A chunk index past 2^32-1 would wrap in the uint32 AAD encoding and share
// the AAD of a low index, so encryption must refuse it rather than seal it.
func TestEncryptChunk_RejectsIndexBeyondUint32(t *testing.T) {
	t.Parallel()
	skipOn32Bit(t)
	a := NewFileEncryptionAdapter(nil)
	wrapped := wideInt(1<<32 + 1)

	frame, err := a.EncryptChunk(context.Background(), []byte("x"), newTestKey(),
		secondary.ChunkMeta{FileID: "f", ChunkIndex: wrapped, TotalChunks: wrapped})

	require.ErrorIs(t, err, secondary.ErrChunkPositionOutOfRange)
	assert.Nil(t, frame)
}

func TestEncryptChunk_RejectsOutOfRangePositions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		index, total int
	}{
		{"zero index", 0, 1},
		{"negative index", -1, 1},
		{"zero total", 1, 0},
		{"negative total", 1, -1},
		{"index above total", 3, 2},
	}
	a := NewFileEncryptionAdapter(nil)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frame, err := a.EncryptChunk(context.Background(), []byte("x"), newTestKey(),
				secondary.ChunkMeta{FileID: "f", ChunkIndex: tc.index, TotalChunks: tc.total})
			require.ErrorIs(t, err, secondary.ErrChunkPositionOutOfRange)
			assert.Nil(t, frame)
		})
	}
}

func TestEncryptChunk_AcceptsMaxUint32Total(t *testing.T) {
	t.Parallel()
	skipOn32Bit(t)
	a := NewFileEncryptionAdapter(nil)
	maxTotal := wideInt(math.MaxUint32)

	frame, err := a.EncryptChunk(context.Background(), []byte("x"), newTestKey(),
		secondary.ChunkMeta{FileID: "f", ChunkIndex: maxTotal, TotalChunks: maxTotal})

	require.NoError(t, err)
	assert.NotEmpty(t, frame)
}

// A file whose expected total wraps to the total of a genuine file must not
// decrypt: the wrapped total is refused before any chunk is opened.
func TestDecryptFileStream_RejectsTotalBeyondUint32(t *testing.T) {
	t.Parallel()
	skipOn32Bit(t)
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	blob := encryptAll(t, a, key, "f", [][]byte{[]byte("only")})

	var out bytes.Buffer
	err := a.DecryptFileStream(context.Background(), bytes.NewReader(blob), &out, key,
		secondary.FileMeta{FileID: "f", TotalChunks: wideInt(1<<32 + 1)})

	require.ErrorIs(t, err, secondary.ErrChunkPositionOutOfRange)
	assert.Zero(t, out.Len())
}

func TestDecryptFileStream_RejectsNegativeTotal(t *testing.T) {
	t.Parallel()
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	blob := encryptAll(t, a, key, "f", [][]byte{[]byte("only")})

	var out bytes.Buffer
	err := a.DecryptFileStream(context.Background(), bytes.NewReader(blob), &out, key,
		secondary.FileMeta{FileID: "f", TotalChunks: -1})

	require.ErrorIs(t, err, secondary.ErrChunkPositionOutOfRange)
	assert.Zero(t, out.Len())
}

// Property: over positions drawn well beyond the uint32 range, encryption
// succeeds exactly when 1 <= idx <= total <= 2^32-1, and accepted positions
// round-trip only at the position they were sealed for.
func TestEncryptChunk_PositionRangeProperty(t *testing.T) {
	skipOn32Bit(t)
	a := NewFileEncryptionAdapter(nil)
	key := newTestKey()
	rapid.Check(t, func(rt *rapid.T) {
		idx := rapid.Int64Range(-2, int64(1)<<33).Draw(rt, "idx")
		total := rapid.Int64Range(-2, int64(1)<<33).Draw(rt, "total")
		inRange := idx >= 1 && idx <= total && total <= math.MaxUint32

		_, err := a.EncryptChunk(context.Background(), []byte("p"), key,
			secondary.ChunkMeta{FileID: "f", ChunkIndex: int(idx), TotalChunks: int(total)})
		if inRange && err != nil {
			rt.Fatalf("in-range position (%d, %d) rejected: %v", idx, total, err)
		}
		if !inRange && !errors.Is(err, secondary.ErrChunkPositionOutOfRange) {
			rt.Fatalf("out-of-range position (%d, %d) accepted or wrong error: %v", idx, total, err)
		}
	})
}

// Property: distinct accepted (idx, total, fileID) triples give distinct AADs.
func TestChunkAAD_InjectiveOverAcceptedPositions(t *testing.T) {
	skipOn32Bit(t)
	pos := func(rt *rapid.T, label string) (int, int, string) {
		total := rapid.Int64Range(1, math.MaxUint32).Draw(rt, label+"total")
		idx := rapid.Int64Range(1, total).Draw(rt, label+"idx")
		id := rapid.StringN(0, 8, -1).Draw(rt, label+"id")
		return int(idx), int(total), id
	}
	rapid.Check(t, func(rt *rapid.T) {
		i1, t1, f1 := pos(rt, "a")
		i2, t2, f2 := pos(rt, "b")
		aad1, err := chunkAAD(f1, i1, t1)
		require.NoError(rt, err)
		aad2, err := chunkAAD(f2, i2, t2)
		require.NoError(rt, err)
		same := i1 == i2 && t1 == t2 && f1 == f2
		if same != bytes.Equal(aad1, aad2) {
			rt.Fatalf("AAD equality %v disagrees with triple equality %v", bytes.Equal(aad1, aad2), same)
		}
	})
}
