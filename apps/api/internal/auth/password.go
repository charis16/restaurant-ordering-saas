package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/restaurant-saas/api/internal/apperr"
)

var phcBase64 = base64.RawStdEncoding

// MinPasswordLength is the minimum accepted password length.
const MinPasswordLength = 8

// MaxPasswordLength guards against hashing unreasonably large inputs.
const MaxPasswordLength = 128

// Params configures Argon2id work factors.
type Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultParams are the production Argon2id parameters (OWASP-aligned).
var DefaultParams = Params{
	MemoryKiB:   64 * 1024,
	Iterations:  3,
	Parallelism: 2,
	SaltLength:  16,
	KeyLength:   32,
}

// Hasher hashes and verifies passwords using Argon2id.
type Hasher struct {
	params Params
}

// NewHasher returns a Hasher using DefaultParams.
func NewHasher() *Hasher { return &Hasher{params: DefaultParams} }

// NewHasherWithParams returns a Hasher using explicit params (used by tests).
func NewHasherWithParams(params Params) *Hasher { return &Hasher{params: params} }

// Hash returns an Argon2id PHC-format hash of the password.
func (h *Hasher) Hash(password string) (string, error) {
	salt := make([]byte, h.params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: generate salt: %w", err)
	}

	key := argon2.IDKey(
		[]byte(password),
		salt,
		h.params.Iterations,
		h.params.MemoryKiB,
		h.params.Parallelism,
		h.params.KeyLength,
	)

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		h.params.MemoryKiB,
		h.params.Iterations,
		h.params.Parallelism,
		phcBase64.EncodeToString(salt),
		phcBase64.EncodeToString(key),
	), nil
}

// Verify reports whether the password matches the encoded Argon2id hash.
func (h *Hasher) Verify(password, encoded string) (bool, error) {
	params, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}

	got := argon2.IDKey([]byte(password), salt, params.Iterations, params.MemoryKiB, params.Parallelism, uint32(len(want)))

	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// ValidatePassword enforces the password policy at API boundaries.
func ValidatePassword(password string) error {
	if len(password) < MinPasswordLength {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "password", Issue: fmt.Sprintf("minimal %d karakter", MinPasswordLength)})
	}
	if len(password) > MaxPasswordLength {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "password", Issue: fmt.Sprintf("maksimal %d karakter", MaxPasswordLength)})
	}
	return nil
}

func decodeHash(encoded string) (Params, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return Params{}, nil, nil, fmt.Errorf("auth: unsupported password hash format")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return Params{}, nil, nil, fmt.Errorf("auth: invalid hash version: %w", err)
	}
	if version != argon2.Version {
		return Params{}, nil, nil, fmt.Errorf("auth: unsupported argon2 version %d", version)
	}

	var params Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.MemoryKiB, &params.Iterations, &params.Parallelism); err != nil {
		return Params{}, nil, nil, fmt.Errorf("auth: invalid hash params: %w", err)
	}

	salt, err := phcBase64.DecodeString(parts[4])
	if err != nil {
		return Params{}, nil, nil, fmt.Errorf("auth: invalid hash salt: %w", err)
	}

	key, err := phcBase64.DecodeString(parts[5])
	if err != nil {
		return Params{}, nil, nil, fmt.Errorf("auth: invalid hash key: %w", err)
	}

	if params.MemoryKiB == 0 || params.Iterations == 0 || params.Parallelism == 0 || len(salt) == 0 || len(key) == 0 {
		return Params{}, nil, nil, fmt.Errorf("auth: invalid hash parameters")
	}

	return params, salt, key, nil
}
