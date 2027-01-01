package locations

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// tokenBytes is the entropy of every opaque token issued here (QR + participant).
const tokenBytes = 32

// newToken returns a raw opaque token together with its SHA-256 hex hash. The
// caller returns the raw value to the client exactly once and persists only the
// hash, so a database leak never reveals a usable token (ADR-021/ADR-030).
func newToken() (raw, hash string, err error) {
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("locations: generate token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, hashToken(raw), nil
}

// hashToken derives the stored hash of an opaque token. It must stay identical
// to the scheme used when the token was first issued.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
