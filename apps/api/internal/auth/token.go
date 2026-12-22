package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	tokenIssuer      = "restaurant-ordering-api"
	accessTokenAlg   = "HS256"
	refreshTokenSize = 32
)

// ErrInvalidToken is returned when an access token cannot be trusted.
var ErrInvalidToken = errors.New("auth: invalid access token")

// TokenManager issues and verifies access tokens and derives refresh token hashes.
type TokenManager struct {
	secret    []byte
	accessTTL time.Duration
}

// NewTokenManager constructs a TokenManager with the given signing secret.
func NewTokenManager(secret string, accessTTL time.Duration) *TokenManager {
	return &TokenManager{secret: []byte(secret), accessTTL: accessTTL}
}

type accessClaims struct {
	jwt.RegisteredClaims
	PlatformAdmin bool `json:"padm,omitempty"`
}

// IssueAccessToken returns a signed short-lived JWT and its expiry.
func (m *TokenManager) IssueAccessToken(userID string, platformAdmin bool) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(m.accessTTL)

	claims := accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    tokenIssuer,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
		PlatformAdmin: platformAdmin,
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: sign access token: %w", err)
	}

	return signed, expiresAt, nil
}

// ParseAccessToken verifies an access token and returns the principal it carries.
func (m *TokenManager) ParseAccessToken(raw string) (*Principal, error) {
	parsed, err := jwt.ParseWithClaims(
		raw,
		&accessClaims{},
		func(token *jwt.Token) (any, error) {
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, ErrInvalidToken
			}
			return m.secret, nil
		},
		jwt.WithValidMethods([]string{accessTokenAlg}),
		jwt.WithIssuer(tokenIssuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}

	claims, ok := parsed.Claims.(*accessClaims)
	if !ok || !parsed.Valid || claims.Subject == "" {
		return nil, ErrInvalidToken
	}

	return &Principal{UserID: claims.Subject, IsPlatformAdmin: claims.PlatformAdmin}, nil
}

// NewRefreshToken returns a cryptographically random opaque token and its hash.
// Only the hash is persisted; the raw token is returned to the client once.
func NewRefreshToken() (raw string, hash string, err error) {
	buf := make([]byte, refreshTokenSize)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("auth: generate refresh token: %w", err)
	}

	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashRefreshToken(raw), nil
}

// HashRefreshToken returns the SHA-256 hex digest used as the stored token hash.
func HashRefreshToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
