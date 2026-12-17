package quality

import (
	"crypto/sha256"
	"encoding/hex"
)

// FingerprintString returns a stable sha256 fingerprint of s.
func FingerprintString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}
