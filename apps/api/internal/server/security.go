package server

import (
	"net/http"
	"net/url"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/httpx"
)

// corsAllowedHeaders are the request headers browser clients may send.
const corsAllowedHeaders = "Authorization, Content-Type, X-Tenant-Id"

// corsAllowedMethods are the HTTP methods browser clients may use.
const corsAllowedMethods = "GET, POST, PATCH, DELETE, OPTIONS"

// CORS allows the configured browser origins to call the API with credentials
// (the HttpOnly refresh cookie requires Allow-Credentials). Only an explicit
// allowlist is honored (SECURITY.md §9).
func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[origin] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if _, ok := allowed[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", corsAllowedMethods)
				w.Header().Set("Access-Control-Allow-Headers", corsAllowedHeaders)
				w.Header().Set("Access-Control-Max-Age", "600")
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets conservative response headers for all API responses
// (SECURITY.md §9). HSTS is intentionally omitted: TLS terminates at the proxy.
func SecurityHeaders() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "no-referrer")
			next.ServeHTTP(w, r)
		})
	}
}

// CSRFProtection rejects cross-site state-changing requests whose Origin (or
// Referer) is not in the allowlist. The SameSite=Lax refresh cookie already
// keeps credentials off cross-site POSTs; validating Origin is defence in depth
// for the cookie-authenticated auth endpoints (SECURITY.md §2). Non-browser
// clients send neither header and are unaffected.
func CSRFProtection(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[origin] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			if origin := requestOrigin(r); origin != "" {
				if _, ok := allowed[origin]; !ok {
					httpx.Fail(w, r, apperr.Forbidden("Origin permintaan tidak diizinkan"))
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

// requestOrigin returns the request Origin, falling back to the origin of the
// Referer header. It returns "" when the request carries neither.
func requestOrigin(r *http.Request) string {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin
	}

	referer := r.Header.Get("Referer")
	if referer == "" {
		return ""
	}
	parsed, err := url.Parse(referer)
	if err != nil || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}
