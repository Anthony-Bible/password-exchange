package crypto

// Differential tests linking the Go file-encryption code to the Lean model in
// tests/formal/lean/PasswordExchange (FileAAD.lean, FileFrame.lean,
// FileScheme.lean). The golden vectors in tests/formal/vectors/vectors.json are
// produced by running the Lean model (`tests/formal/run.sh --vectors`), so if
// the Go encodings drift from the model these tests fail.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/secondary"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

type formalVectors struct {
	U32BE []struct {
		N   uint64 `json:"n"`
		Hex string `json:"hex"`
	} `json:"u32be"`
	AAD []struct {
		Idx    uint64 `json:"idx"`
		Total  uint64 `json:"total"`
		FileID string `json:"fileID"`
		Hex    string `json:"hex"`
	} `json:"aad"`
	Frames []struct {
		Body  string `json:"body"`
		Frame string `json:"frame"`
	} `json:"frames"`
	FrameRejects []struct {
		Name        string `json:"name"`
		Input       string `json:"input"`
		MaxFrame    int64  `json:"maxFrame"`
		TotalChunks int    `json:"totalChunks"`
		OK          bool   `json:"ok"`
		Written     string `json:"written"`
	} `json:"frameRejects"`
}

// loadFormalVectors reads the model's golden vectors. A missing file is a
// failure, not a skip: a silently skipped differential test proves nothing.
func loadFormalVectors(t *testing.T) formalVectors {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "..", "..", "..", "tests", "formal", "vectors", "vectors.json")
	raw, err := os.ReadFile(path)
	require.NoError(t, err, "golden vectors missing; run tests/formal/run.sh --vectors")
	var v formalVectors
	require.NoError(t, json.Unmarshal(raw, &v))
	require.NotEmpty(t, v.AAD)
	require.NotEmpty(t, v.FrameRejects)
	return v
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

// u32beModel is the Lean `u32be`: the low 32 bits of n, big-endian.
func u32beModel(n uint64) []byte {
	return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
}

func TestFormal_U32BE_MatchesModelVectors(t *testing.T) {
	for _, c := range loadFormalVectors(t).U32BE {
		var got [4]byte
		binary.BigEndian.PutUint32(got[:], uint32(c.N))
		assert.Equal(t, c.Hex, hex.EncodeToString(got[:]), "n=%d", c.N)
	}
}

// inRangeModel is the Lean `InRange`: 1 <= idx <= total < 2^32.
func inRangeModel(idx, total int64) bool {
	return idx >= 1 && idx <= total && total < 1<<32
}

// TestFormal_ChunkAAD_MatchesModelVectors checks the raw encoder against the
// model's `aad` vectors, wrapping cases included, and that the checked
// chunkAAD returns exactly those bytes in range and refuses the rest
// (`chunkAAD` in FileAAD.lean).
func TestFormal_ChunkAAD_MatchesModelVectors(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("the vectors include positions past 2^32")
	}
	for _, c := range loadFormalVectors(t).AAD {
		got := encodeChunkAAD(c.FileID, int(c.Idx), int(c.Total))
		assert.Equal(t, c.Hex, hex.EncodeToString(got), "idx=%d total=%d fileID=%q", c.Idx, c.Total, c.FileID)

		checked, err := chunkAAD(c.FileID, int(c.Idx), int(c.Total))
		if inRangeModel(int64(c.Idx), int64(c.Total)) {
			require.NoError(t, err, "idx=%d total=%d", c.Idx, c.Total)
			assert.Equal(t, c.Hex, hex.EncodeToString(checked))
		} else {
			require.ErrorIs(t, err, secondary.ErrChunkPositionOutOfRange, "idx=%d total=%d", c.Idx, c.Total)
			assert.Nil(t, checked)
		}
	}
}

// TestFormal_ChunkAAD_Property checks chunkAAD against the Lean definition
// `chunkAAD i t f = if InRange i t then some (u32be i ++ u32be t ++ f) else none`
// on positions drawn well past the uint32 range, and that every accepted
// encoding splits back into its inputs (chunkAAD_injective).
func TestFormal_ChunkAAD_Property(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("draws positions past 2^32")
	}
	rapid.Check(t, func(rt *rapid.T) {
		idx := rapid.Int64Range(-2, 1<<33).Draw(rt, "idx")
		total := rapid.Int64Range(-2, 1<<33).Draw(rt, "total")
		fileID := rapid.String().Draw(rt, "fileID")

		got, err := chunkAAD(fileID, int(idx), int(total))

		if !inRangeModel(idx, total) {
			if !errors.Is(err, secondary.ErrChunkPositionOutOfRange) || got != nil {
				rt.Fatalf("chunkAAD(%q,%d,%d) = %x, %v; model refuses it", fileID, idx, total, got, err)
			}
			return
		}
		if err != nil {
			rt.Fatalf("chunkAAD(%q,%d,%d) rejected an in-range position: %v", fileID, idx, total, err)
		}
		want := append(append(u32beModel(uint64(idx)), u32beModel(uint64(total))...), fileID...)
		if !bytes.Equal(got, want) {
			rt.Fatalf("chunkAAD(%q,%d,%d) = %x, model = %x", fileID, idx, total, got, want)
		}
		if int64(binary.BigEndian.Uint32(got[0:4])) != idx ||
			int64(binary.BigEndian.Uint32(got[4:8])) != total ||
			string(got[8:]) != fileID {
			rt.Fatalf("chunkAAD(%q,%d,%d) does not decode back to its inputs", fileID, idx, total)
		}
	})
}

// TestFormal_Frame_MatchesModelVectors checks the model's frame encoding
// (u32be(len body) ++ body) on its vectors and that every frame EncryptChunk
// emits has that shape.
func TestFormal_Frame_MatchesModelVectors(t *testing.T) {
	for _, c := range loadFormalVectors(t).Frames {
		body := mustHex(t, c.Body)
		frame := mustHex(t, c.Frame)
		require.Len(t, frame, 4+len(body))
		assert.Equal(t, uint32(len(body)), binary.BigEndian.Uint32(frame[:4]))
		assert.Equal(t, body, frame[4:])
	}

	a := NewFileEncryptionAdapter(nil)
	key := bytes.Repeat([]byte{7}, 32)
	rapid.Check(t, func(rt *rapid.T) {
		data := rapid.SliceOfN(rapid.Byte(), 0, 512).Draw(rt, "data")
		frame, err := a.EncryptChunk(context.Background(), data, key,
			secondary.ChunkMeta{FileID: "f", ChunkIndex: 1, TotalChunks: 1})
		if err != nil {
			rt.Fatal(err)
		}
		if int(binary.BigEndian.Uint32(frame[:4])) != len(frame)-4 {
			rt.Fatalf("length prefix %x does not match body length %d", frame[:4], len(frame)-4)
		}
		if len(frame)-4 != 12+len(data)+16 {
			rt.Fatalf("body length %d, want nonce+ct+tag = %d", len(frame)-4, 12+len(data)+16)
		}
	})
}

// TestFormal_FrameRejects_MatchesModel feeds the model's pre-AEAD rejection
// cases to DecryptFileStream: each must fail with nothing written.
func TestFormal_FrameRejects_MatchesModel(t *testing.T) {
	a := NewFileEncryptionAdapter(nil)
	key := bytes.Repeat([]byte{7}, 32)
	for _, c := range loadFormalVectors(t).FrameRejects {
		t.Run(c.Name, func(t *testing.T) {
			var out bytes.Buffer
			err := a.DecryptFileStream(context.Background(), bytes.NewReader(mustHex(t, c.Input)), &out, key,
				secondary.FileMeta{FileID: "c34", TotalChunks: c.TotalChunks, MaxFrameSize: c.MaxFrame})
			assert.Equal(t, c.OK, err == nil, "err=%v", err)
			assert.Equal(t, c.Written, hex.EncodeToString(out.Bytes()))
		})
	}
}

type formalChunk struct {
	data  []byte
	frame []byte
}

func sealFormalFile(rt *rapid.T, a *FileEncryptionAdapter, key []byte, fileID string, chunks [][]byte) []formalChunk {
	out := make([]formalChunk, len(chunks))
	for i, d := range chunks {
		f, err := a.EncryptChunk(context.Background(), d, key,
			secondary.ChunkMeta{FileID: fileID, ChunkIndex: i + 1, TotalChunks: len(chunks)})
		if err != nil {
			rt.Fatal(err)
		}
		out[i] = formalChunk{data: d, frame: f}
	}
	return out
}

func joinFrames(cs []formalChunk) []byte {
	var b []byte
	for _, c := range cs {
		b = append(b, c.frame...)
	}
	return b
}

// TestFormal_FileScheme_Property exercises the Go code on the file-scheme
// theorems: file_roundtrip, stream_output_is_prefix, reorder_rejected,
// truncate_rejected, extend_rejected and splice_rejected.
func TestFormal_FileScheme_Property(t *testing.T) {
	a := NewFileEncryptionAdapter(nil)
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		key := rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(rt, "key")
		fileID := rapid.StringN(1, 16, -1).Draw(rt, "fileID")
		chunks := rapid.SliceOfN(rapid.SliceOfN(rapid.Byte(), 0, 64), 1, 6).Draw(rt, "chunks")
		n := len(chunks)
		sealed := sealFormalFile(rt, a, key, fileID, chunks)
		meta := secondary.FileMeta{FileID: fileID, TotalChunks: n}

		// file_roundtrip
		got, err := a.DecryptFile(ctx, joinFrames(sealed), key, meta)
		if err != nil {
			rt.Fatalf("honest file rejected: %v", err)
		}
		if !bytes.Equal(got, bytes.Join(chunks, nil)) {
			rt.Fatalf("roundtrip mismatch")
		}

		// assertRejectedPrefix: the stream must fail, and what it wrote must be
		// chunks 1..j of the genuine file for some j (stream_output_is_prefix).
		assertRejectedPrefix := func(what string, input []byte, m secondary.FileMeta) {
			var out bytes.Buffer
			if err := a.DecryptFileStream(ctx, bytes.NewReader(input), &out, key, m); err == nil {
				rt.Fatalf("%s accepted", what)
			}
			for j := 0; j <= n; j++ {
				if bytes.Equal(out.Bytes(), bytes.Join(chunks[:j], nil)) {
					return
				}
			}
			rt.Fatalf("%s wrote %x, not a prefix of the genuine chunks", what, out.Bytes())
		}

		// truncate_rejected
		cut := rapid.IntRange(0, n-1).Draw(rt, "cut")
		assertRejectedPrefix("truncation", joinFrames(sealed[:cut]), meta)

		// extend_rejected: append a genuine frame from the same file
		extra := sealed[rapid.IntRange(0, n-1).Draw(rt, "extra")]
		assertRejectedPrefix("extension", append(joinFrames(sealed), extra.frame...), meta)

		// reorder_rejected: swap two positions holding different frames
		if n >= 2 {
			i := rapid.IntRange(0, n-2).Draw(rt, "i")
			j := rapid.IntRange(i+1, n-1).Draw(rt, "j")
			re := append([]formalChunk(nil), sealed...)
			re[i], re[j] = re[j], re[i]
			assertRejectedPrefix("reorder", joinFrames(re), meta)
		}

		// splice_rejected: a frame sealed for another file at the same position
		other := sealFormalFile(rt, a, key, fileID+"x", chunks)
		k := rapid.IntRange(0, n-1).Draw(rt, "k")
		sp := append([]formalChunk(nil), sealed...)
		sp[k] = other[k]
		assertRejectedPrefix("splice", joinFrames(sp), meta)
	})
}
