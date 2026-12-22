package auth

import (
	"net/http"
	"strings"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/httpx"
)

const bearerPrefix = "Bearer "

// Authenticate requires a valid Bearer access token and stores the principal.
func Authenticate(tokens *TokenManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := bearerToken(r)
			if raw == "" {
				httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
				return
			}

			principal, err := tokens.ParseAccessToken(raw)
			if err != nil {
				httpx.Fail(w, r, apperr.Unauthorized("Sesi tidak valid, silakan login kembali"))
				return
			}

			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), principal)))
		})
	}
}

// RequirePlatformAdmin restricts a route to platform-scope administrators.
func RequirePlatformAdmin() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if !ok {
				httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
				return
			}
			if !principal.IsPlatformAdmin {
				httpx.Fail(w, r, apperr.Forbidden("Akses ditolak"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if len(header) <= len(bearerPrefix) || !strings.EqualFold(header[:len(bearerPrefix)], bearerPrefix) {
		return ""
	}
	return strings.TrimSpace(header[len(bearerPrefix):])
}
