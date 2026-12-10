package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func decodeError(t *testing.T, body []byte) Error {
	t.Helper()
	var out struct{ Error Error }
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("bad error body %q: %v", body, err)
	}
	return out.Error
}

func TestFailHidesInternalCauses(t *testing.T) {
	h := Adapt(discard, func(http.ResponseWriter, *http.Request) error {
		return errors.New("dial tcp 10.0.0.5:5432: password authentication failed")
	})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("cause leaked: %s", rec.Body)
	}
	if e := decodeError(t, rec.Body.Bytes()); e.Code != "internal" {
		t.Fatalf("code = %q", e.Code)
	}
}

func TestValidationCarriesFieldDetails(t *testing.T) {
	h := Adapt(discard, func(http.ResponseWriter, *http.Request) error {
		return Validation(map[string]string{"name": "is required"})
	})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	e := decodeError(t, rec.Body.Bytes())
	if rec.Code != 400 || e.Code != "validation_error" || e.Details["name"] != "is required" {
		t.Fatalf("got %d %+v", rec.Code, e)
	}
}

func TestDecodeIsStrict(t *testing.T) {
	type in struct {
		Name string `json:"name"`
	}
	cases := map[string]string{
		"unknown field": `{"name":"a","admin":true}`,
		"two values":    `{"name":"a"}{"name":"b"}`,
		"empty":         ``,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if err := Decode(r, &in{}); AsError(err).Status != http.StatusBadRequest {
				t.Fatalf("err = %v", err)
			}
		})
	}

	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"a"}`))
	r.Header.Set("Content-Type", "text/plain")
	if err := Decode(r, &in{}); AsError(err).Status != http.StatusUnsupportedMediaType {
		t.Fatalf("content type not checked: %v", err)
	}
}

func TestMaxBodyRejectsLargeBodies(t *testing.T) {
	var got error
	h := MaxBody(8)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, got = io.ReadAll(r.Body)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, 64))))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("declared length not checked: %d", rec.Code)
	}

	// a chunked body has no declared length: the reader stops it
	req := httptest.NewRequest(http.MethodPost, "/", io.MultiReader(bytes.NewReader(make([]byte, 64))))
	req.ContentLength = -1
	h.ServeHTTP(httptest.NewRecorder(), req)
	var tooLarge *http.MaxBytesError
	if !errors.As(got, &tooLarge) {
		t.Fatalf("streamed body not limited: %v", got)
	}
}

func TestRequestIDIsKeptOrCreated(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get(RequestIDHeader)
	}))

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(RequestIDHeader, "abc12345-gateway")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if seen != "abc12345-gateway" || rec.Header().Get(RequestIDHeader) != seen {
		t.Fatalf("incoming id not kept: %q", seen)
	}

	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(RequestIDHeader, "<script>")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if !validRequestID.MatchString(seen) || seen == "<script>" {
		t.Fatalf("malformed id accepted: %q", seen)
	}
}

func TestRecoverReturns500(t *testing.T) {
	h := Recover(discard)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
