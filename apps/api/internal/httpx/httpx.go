// Package httpx implements the stable success/error envelopes and request/response
// helpers described in docs/API.md.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/restaurant-saas/api/internal/apperr"
)

// MaxBodyBytes caps request bodies to protect the API from oversized payloads.
const MaxBodyBytes = 1 << 20 // 1 MiB

type loggerKey struct{}

// SetLogger stores a structured logger in the request context.
func SetLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

// LoggerFromContext returns the request logger, or a discarding logger when absent.
func LoggerFromContext(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok && logger != nil {
		return logger
	}
	return slog.New(slog.DiscardHandler)
}

// Envelope is the success response shape: {"data": ..., "meta": ...}.
type Envelope struct {
	Data any `json:"data,omitempty"`
	Meta any `json:"meta,omitempty"`
}

type errorBody struct {
	Code    apperr.Code     `json:"code"`
	Message string          `json:"message"`
	Details []apperr.Detail `json:"details,omitempty"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

// WriteJSON writes an arbitrary JSON payload with the given status code.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// OK writes a 200 response with a data envelope.
func OK(w http.ResponseWriter, data any) {
	WriteJSON(w, http.StatusOK, Envelope{Data: data})
}

// Created writes a 201 response with a data envelope.
func Created(w http.ResponseWriter, data any) {
	WriteJSON(w, http.StatusCreated, Envelope{Data: data})
}

// NoContent writes a 204 response without a body.
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// Fail maps an error to a stable error envelope and HTTP status code.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	appErr, ok := apperr.As(err)
	if !ok {
		LoggerFromContext(r.Context()).ErrorContext(r.Context(), "unhandled error", "error", err)
		appErr = apperr.Internal(err)
	} else if appErr.Code == apperr.CodeInternal {
		LoggerFromContext(r.Context()).ErrorContext(r.Context(), "internal error", "error", appErr)
	}

	WriteJSON(w, Status(appErr.Code), errorEnvelope{Error: errorBody{
		Code:    appErr.Code,
		Message: appErr.Message,
		Details: appErr.Details,
	}})
}

// Status maps a stable error code to an HTTP status code.
func Status(code apperr.Code) int {
	switch code {
	case apperr.CodeValidation:
		return http.StatusBadRequest
	case apperr.CodeUnauthorized:
		return http.StatusUnauthorized
	case apperr.CodeForbidden, apperr.CodeTenantContextInvalid:
		return http.StatusForbidden
	case apperr.CodeNotFound:
		return http.StatusNotFound
	case apperr.CodeConflict, apperr.CodeDestinationTableOccupied:
		return http.StatusConflict
	case apperr.CodeRateLimited:
		return http.StatusTooManyRequests
	case apperr.CodeUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// DecodeJSON strictly decodes a JSON request body into dst.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return apperr.Validation("Request body wajib diisi")
		}
		return apperr.Validation("Request body tidak valid")
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.Validation("Request body hanya boleh berisi satu objek JSON")
	}

	return nil
}

// Pagination bounds, applied to every list endpoint (API.md §1).
const (
	DefaultPageLimit = 20
	MaxPageLimit     = 100
)

// Pagination parses the page/limit query parameters into a bounded limit and offset.
func Pagination(r *http.Request) (limit, offset int32, err error) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil || parsed < 1 {
			return 0, 0, apperr.Validation("Request tidak valid", apperr.Detail{Field: "page", Issue: "harus bilangan bulat positif"})
		}
		page = parsed
	}

	pageLimit := DefaultPageLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil || parsed < 1 {
			return 0, 0, apperr.Validation("Request tidak valid", apperr.Detail{Field: "limit", Issue: "harus bilangan bulat positif"})
		}
		pageLimit = parsed
	}
	if pageLimit > MaxPageLimit {
		pageLimit = MaxPageLimit
	}

	return int32(pageLimit), int32((page - 1) * pageLimit), nil
}

// SearchLimit parses the ?limit= of a search endpoint. It returns 0 when the
// parameter is absent, which a search service reads as "use the default"; the
// upper bound is applied there too (textsearch.ClampLimit), so a search limit is
// capped in exactly one place. Unlike Pagination there is no page or offset: a
// search returns one ranked best-N page.
func SearchLimit(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 {
		return 0, apperr.Validation("Request tidak valid", apperr.Detail{Field: "limit", Issue: "harus bilangan bulat positif"})
	}
	return parsed, nil
}
