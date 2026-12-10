package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shamshodbekdev/mobil-panel/internal/platform/logx"
)

// JSON writes v with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// NoContent writes 204.
func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// Fail writes err as a JSON error. Server-side failures are logged with their
// cause; the client only sees the stable code and message.
func Fail(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	e := AsError(err)
	if e.Status >= 500 {
		logx.FromContext(r.Context(), log).Error("request failed",
			slog.String("code", e.Code), slog.Any("error", err))
	}
	JSON(w, e.Status, map[string]any{"error": e})
}

// Decode reads a JSON body into dst: unknown fields and trailing data are rejected.
func Decode(r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return NewError(http.StatusUnsupportedMediaType, "unsupported_media_type", "Send JSON.")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return ErrTooLarge
		}
		if errors.Is(err, io.EOF) {
			return ErrBadRequest.WithDetails(map[string]any{"body": "is empty"})
		}
		return ErrBadRequest.WithCause(err)
	}
	if dec.More() {
		return ErrBadRequest.WithDetails(map[string]any{"body": "must contain one JSON value"})
	}
	return nil
}

// Handler is an http.Handler that returns an error instead of writing it.
type Handler func(w http.ResponseWriter, r *http.Request) error

// Adapt turns a Handler into an http.HandlerFunc that renders returned errors.
func Adapt(log *slog.Logger, h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			Fail(w, r, log, err)
		}
	}
}
