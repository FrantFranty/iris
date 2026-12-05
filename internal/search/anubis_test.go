package search

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// Difficulty counts leading HEX ZERO digits (16^-d), not bits: the
// solver must find a nonce whose digest starts with d/2 zero bytes
// (plus a high nibble for odd d). Difficulty 6 → 3 zero bytes; the
// find must exist quickly (probability 1/16^6 ≈ 1/16M, feasible fast).
func TestAnubisSolverFindsValidNonce(t *testing.T) {
	// Deterministic, easy challenge for the test: difficulty 3.
	data := "deterministic-test-random-data"
	diff := 3
	nonce, digest := anubisSolve(data, diff)
	if nonce == "" {
		t.Fatal("solver found no nonce")
	}
	sum, _ := hex.DecodeString(digest)
	if !anubisDifficultyOK(sumBytes(sum), diff) {
		t.Fatalf("digest does not satisfy difficulty: %s", digest)
	}
	// Verify with independent sha256: response = sha256(data + nonce).
	want := sha256.Sum256([]byte(data + nonce))
	if hex.EncodeToString(want[:]) != digest {
		t.Fatalf("digest mismatch: got %s", digest)
	}
}

// anubisDifficultyOK must reject digests with too few leading zeros.
func TestAnubisDifficultyOKRejects(t *testing.T) {
	sum := sha256.Sum256([]byte("hello world")) // unlikely to start with zeros
	if anubisDifficultyOK(sum, 4) {
		t.Fatal("accepted a digest that does not meet difficulty 4")
	}
	if !anubisDifficultyOK([32]byte{}, 8) {
		t.Fatal("all-zero digest must satisfy any difficulty")
	}
}

func sumBytes(b []byte) [32]byte {
	var out [32]byte
	copy(out[:], b)
	return out
}
