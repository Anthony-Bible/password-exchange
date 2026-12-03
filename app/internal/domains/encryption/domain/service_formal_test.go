package domain

// Differential tests linking the message wire format to the Lean model in
// tests/formal/lean/PasswordExchange/MessageScheme.lean. The model's b64enc and
// b64dec stand for base64.URLEncoding.EncodeToString and DecodeString, which
// Encrypt and Decrypt use; the golden vectors are produced by running the model
// (`tests/formal/run.sh --vectors`), so a drift between the two fails here.

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/encryption/ports/contracts"
	"pgregory.net/rapid"
)

type b64Vectors struct {
	Enc []struct {
		Bytes string `json:"bytes"`
		B64   string `json:"b64"`
	} `json:"b64enc"`
	Dec []struct {
		B64   string `json:"b64"`
		OK    bool   `json:"ok"`
		Bytes string `json:"bytes"`
	} `json:"b64dec"`
}

// loadB64Vectors fails, rather than skips, when the vectors are missing.
func loadB64Vectors(t *testing.T) b64Vectors {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "..", "tests", "formal", "vectors", "vectors.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden vectors missing (run tests/formal/run.sh --vectors): %v", err)
	}
	var v b64Vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	if len(v.Enc) == 0 || len(v.Dec) == 0 {
		t.Fatalf("vectors.json has no base64 cases")
	}
	return v
}

func TestFormal_B64Enc_MatchesModelVectors(t *testing.T) {
	for _, c := range loadB64Vectors(t).Enc {
		b, err := hex.DecodeString(c.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		if got := base64.URLEncoding.EncodeToString(b); got != c.B64 {
			t.Errorf("encode %s: got %q, model %q", c.Bytes, got, c.B64)
		}
	}
}

// TestFormal_B64Dec_MatchesModelVectors includes the malleable inputs the model
// proves (b64_malleable): non-zero trailing bits and ignored CR/LF decode to
// the same bytes as the canonical string.
func TestFormal_B64Dec_MatchesModelVectors(t *testing.T) {
	for _, c := range loadB64Vectors(t).Dec {
		got, err := base64.URLEncoding.DecodeString(c.B64)
		if (err == nil) != c.OK {
			t.Errorf("decode %q: err=%v, model ok=%v", c.B64, err, c.OK)
			continue
		}
		if c.OK && hex.EncodeToString(got) != c.Bytes {
			t.Errorf("decode %q: got %x, model %s", c.B64, got, c.Bytes)
		}
	}
}

// TestFormal_MessageScheme_Property checks the message theorems on the Go
// service: msg_roundtrip (Decrypt returns base64url of the plaintext),
// msg_short_rejected (decoded wire < 12 bytes) and msg_key_len_rejected.
func TestFormal_MessageScheme_Property(t *testing.T) {
	svc := newTestService()
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		key := rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(rt, "key")
		pt := rapid.SliceOfN(rapid.Byte(), 0, 256).Draw(rt, "pt")

		enc, err := svc.Encrypt(ctx, contracts.EncryptionRequest{Plaintext: []string{string(pt)}, Key: key})
		if err != nil {
			rt.Fatal(err)
		}
		dec, err := svc.Decrypt(ctx, contracts.DecryptionRequest{Ciphertext: enc.Ciphertext, Key: key})
		if err != nil {
			rt.Fatalf("honest ciphertext rejected: %v", err)
		}
		got, err := base64.URLEncoding.DecodeString(dec.Plaintext[0])
		if err != nil || string(got) != string(pt) {
			rt.Fatalf("roundtrip: got %x err %v, want %x", got, err, pt)
		}

		short := rapid.SliceOfN(rapid.Byte(), 0, 11).Draw(rt, "short")
		_, err = svc.Decrypt(ctx, contracts.DecryptionRequest{
			Ciphertext: []string{base64.URLEncoding.EncodeToString(short)}, Key: key,
		})
		if !errors.Is(err, ErrInvalidCiphertext) {
			rt.Fatalf("short wire %x: got %v, want ErrInvalidCiphertext", short, err)
		}

		badLen := rapid.IntRange(0, 64).Filter(func(n int) bool { return n != 32 }).Draw(rt, "badLen")
		badKey := make([]byte, badLen)
		if _, err := svc.Encrypt(ctx, contracts.EncryptionRequest{Plaintext: []string{"x"}, Key: badKey}); !errors.Is(err, ErrInvalidKeyLength) {
			rt.Fatalf("Encrypt with %d-byte key: got %v", badLen, err)
		}
		if _, err := svc.Decrypt(ctx, contracts.DecryptionRequest{Ciphertext: enc.Ciphertext, Key: badKey}); !errors.Is(err, ErrInvalidKeyLength) {
			rt.Fatalf("Decrypt with %d-byte key: got %v", badLen, err)
		}
	})
}
