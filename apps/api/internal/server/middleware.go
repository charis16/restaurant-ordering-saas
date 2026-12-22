package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/restaurant-saas/api/internal/httpx"
)

// RequestLogger logs each request and injects a request-scoped logger so error
// handling can log with the same context.
func RequestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrapped := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()
			requestID := middleware.GetReqID(r.Context())
			requestLogger := logger.With("request_id", requestID)

			defer func() {
				requestLogger.Info("http request",
					"method", r.Method,
					"path", r.URL.Path,
					"status", wrapped.Status(),
					"bytes", wrapped.BytesWritten(),
					"duration_ms", time.Since(start).Milliseconds(),
				)
			}()

			next.ServeHTTP(wrapped, r.WithContext(httpx.SetLogger(r.Context(), requestLogger)))
		})
	}
}
