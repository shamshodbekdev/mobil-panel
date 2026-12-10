package httpx

import (
	"errors"
	"fmt"
	"net/http"
)

// Error is an API error with a stable machine-readable code. The JSON shape
// matches the rest of the platform:
//
//	{"error": {"code": "not_found", "message": "...", "details": {...}}}
type Error struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	cause   error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.cause)
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

// WithCause keeps the underlying error for logs; it is never sent to clients.
func (e *Error) WithCause(err error) *Error {
	c := *e
	c.cause = err
	return &c
}

// WithDetails attaches field-level details (validation errors).
func (e *Error) WithDetails(details map[string]any) *Error {
	c := *e
	c.Details = details
	return &c
}

// NewError builds an Error.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Common errors.
var (
	ErrBadRequest   = NewError(http.StatusBadRequest, "bad_request", "The request is malformed.")
	ErrUnauthorized = NewError(http.StatusUnauthorized, "not_authenticated", "Authentication is required.")
	ErrForbidden    = NewError(http.StatusForbidden, "forbidden", "You cannot perform this action.")
	ErrNotFound     = NewError(http.StatusNotFound, "not_found", "Not found.")
	ErrConflict     = NewError(http.StatusConflict, "conflict", "The request conflicts with the current state.")
	ErrTooLarge     = NewError(http.StatusRequestEntityTooLarge, "too_large", "The request body is too large.")
	ErrRateLimited  = NewError(http.StatusTooManyRequests, "rate_limited", "Too many requests. Try again shortly.")
	ErrUnavailable  = NewError(http.StatusServiceUnavailable, "unavailable", "The service is temporarily unavailable.")
	ErrInternal     = NewError(http.StatusInternalServerError, "internal", "Something went wrong on our side.")
)

// Validation returns a 400 with one message per field.
func Validation(fields map[string]string) *Error {
	details := make(map[string]any, len(fields))
	for k, v := range fields {
		details[k] = v
	}
	return NewError(http.StatusBadRequest, "validation_error", "Some fields are invalid.").WithDetails(details)
}

// AsError converts any error into an *Error, defaulting to 500.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return ErrInternal.WithCause(err)
}
