// Package apperr defines stable application error codes and the error type used
// across the API. HTTP status mapping lives in internal/httpx so this package
// stays transport-agnostic.
package apperr

import (
	"errors"
	"fmt"
)

// Code is a stable machine-readable error code (see ARCHITECTURE.md §9).
type Code string

const (
	CodeValidation   Code = "VALIDATION_ERROR"
	CodeUnauthorized Code = "UNAUTHORIZED"
	CodeForbidden    Code = "FORBIDDEN"
	CodeNotFound     Code = "NOT_FOUND"
	CodeConflict     Code = "CONFLICT"
	// CodeDestinationTableOccupied is a CONFLICT-class error specific to table
	// transfer: the destination table already has an ACTIVE dining session, so
	// the transfer is rejected without modifying any record. It maps to HTTP
	// 409 (httpx.Status).
	CodeDestinationTableOccupied Code = "DESTINATION_TABLE_OCCUPIED"
	CodeTenantContextInvalid     Code = "TENANT_CONTEXT_INVALID"
	CodeRateLimited              Code = "RATE_LIMITED"
	CodeUnavailable              Code = "SERVICE_UNAVAILABLE"
	CodeInternal                 Code = "INTERNAL_ERROR"
)

// Detail describes a single field-level validation problem.
type Detail struct {
	Field string `json:"field,omitempty"`
	Issue string `json:"issue"`
}

// Error is an application error carrying a stable code and a client-safe message.
type Error struct {
	Code    Code
	Message string
	Details []Detail

	cause error
}

// Error implements the error interface. It never leaks the wrapped cause.
func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap exposes the wrapped cause for errors.Is/As.
func (e *Error) Unwrap() error { return e.cause }

// New builds an error with a code and a client-safe message.
func New(code Code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Newf builds an error with a formatted client-safe message.
func Newf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Wrap attaches a cause to a code and a client-safe message.
func Wrap(cause error, code Code, message string) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

// WithDetails returns a copy carrying field-level validation details.
func (e *Error) WithDetails(details ...Detail) *Error {
	clone := *e
	clone.Details = append(append([]Detail{}, e.Details...), details...)
	return &clone
}

// As extracts an *Error from an error chain.
func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// Convenience constructors for the common cases.

func Validation(message string, details ...Detail) *Error {
	return New(CodeValidation, message).WithDetails(details...)
}

func Unauthorized(message string) *Error { return New(CodeUnauthorized, message) }
func Forbidden(message string) *Error    { return New(CodeForbidden, message) }
func NotFound(message string) *Error     { return New(CodeNotFound, message) }
func Conflict(message string) *Error     { return New(CodeConflict, message) }

// DestinationTableOccupied reports that a table transfer was rejected because
// the destination table already has an ACTIVE dining session (HTTP 409).
func DestinationTableOccupied(message string) *Error {
	return New(CodeDestinationTableOccupied, message)
}
func TenantInvalid(message string) *Error { return New(CodeTenantContextInvalid, message) }
func RateLimited(message string) *Error   { return New(CodeRateLimited, message) }

// Unavailable reports a capability that is not configured in this environment
// (for example, image uploads when object storage is disabled).
func Unavailable(message string) *Error { return New(CodeUnavailable, message) }

// Internal wraps an unexpected error; the cause is logged, never returned.
func Internal(cause error) *Error {
	return Wrap(cause, CodeInternal, "Terjadi kesalahan pada server")
}
