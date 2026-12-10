package gateway

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
)

const secret = "gateway-test-secret-gateway-test-sec"

func tok(t *testing.T, sub string) string {
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": sub, "token_type": "access", "iss": "xosting-auth", "aud": "xosting-api",
		"exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type seen struct {
	path, xff, auth, rid string
}

func setup(t *testing.T, perMinute, burst int) (http.Handler, *seen) {
	got := &seen{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = seen{r.URL.Path, r.Header.Get("X-Forwarded-For"), r.Header.Get("Authorization"), r.Header.Get("X-Request-Id")}
		w.Header().Set("Server", "secret-version/1.2")
		io.WriteString(w, "ok")
	}))
	t.Cleanup(up.Close)
	u, _ := url.Parse(up.URL)
	g := New(Options{
		Routes:       []Route{{Prefix: "/api/panel/", Upstream: u, Heavy: []string{"/files/upload"}}},
		Verifier:     auth.NewVerifier(secret, "xosting-auth", "xosting-api"),
		Limiter:      NewLimiter(perMinute, burst),
		HeavyLimiter: NewLimiter(1, 1),
		IPLimiter:    NewLimiter(6000, 1000),
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return g.Handler(), got
}

func req(h http.Handler, method, path, token string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestProxiesAuthenticatedRequests(t *testing.T) {
	h, got := setup(t, 600, 100)
	token := tok(t, "u1")
	rec := req(h, "GET", "/api/panel/v1/accounts", token, map[string]string{
		"X-Real-IP": "203.0.113.7", "X-Forwarded-For": "1.2.3.4",
	})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got.path != "/v1/accounts" || got.auth != "Bearer "+token || got.rid == "" {
		t.Fatalf("upstream saw %+v", got)
	}
	if got.xff != "203.0.113.7" {
		t.Fatalf("spoofed X-Forwarded-For passed through: %q", got.xff)
	}
	if rec.Header().Get("Server") != "" {
		t.Fatal("upstream Server header leaked")
	}
}

func TestRejectsBeforeTheUpstream(t *testing.T) {
	h, got := setup(t, 600, 100)
	cases := []struct {
		path, token string
		code        int
	}{
		{"/api/panel/v1/accounts", "", 401},
		{"/api/panel/v1/accounts", "garbage", 401},
		{"/api/other/x", tok(t, "u1"), 404},
		{"/api/panel/../insights/v1/x", tok(t, "u1"), 400},
	}
	for _, c := range cases {
		if rec := req(h, "GET", c.path, c.token, nil); rec.Code != c.code {
			t.Errorf("%s: %d, want %d", c.path, rec.Code, c.code)
		}
	}
	if got.path != "" {
		t.Fatalf("upstream reached: %+v", got)
	}
}

func TestRateLimitsPerUser(t *testing.T) {
	h, _ := setup(t, 60, 3)
	a, b := tok(t, "alice"), tok(t, "bob")
	for i := 0; i < 3; i++ {
		if rec := req(h, "GET", "/api/panel/v1/accounts", a, nil); rec.Code != 200 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := req(h, "GET", "/api/panel/v1/accounts", a, nil)
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("burst exceeded: %d", rec.Code)
	}
	if rec := req(h, "GET", "/api/panel/v1/accounts", b, nil); rec.Code != 200 {
		t.Fatalf("another user throttled: %d", rec.Code)
	}

	// uploads have their own, smaller bucket
	if rec := req(h, "PUT", "/api/panel/v1/accounts/x/files/upload", b, nil); rec.Code != 200 {
		t.Fatalf("first upload: %d", rec.Code)
	}
	if rec := req(h, "PUT", "/api/panel/v1/accounts/x/files/upload", b, nil); rec.Code != 429 {
		t.Fatalf("second upload: %d", rec.Code)
	}
}

func TestLimiterRefills(t *testing.T) {
	l := NewLimiter(60, 1)
	now := time.Now()
	l.now = func() time.Time { return now }
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("first")
	}
	if ok, wait := l.Allow("k"); ok || wait <= 0 || wait > time.Second {
		t.Fatalf("second: %v %v", ok, wait)
	}
	now = now.Add(time.Second)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("not refilled")
	}
}

func TestPublicPrefixNeedsNoTokenForGETOnly(t *testing.T) {
	got := &seen{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path = r.URL.Path
		io.WriteString(w, "ok")
	}))
	t.Cleanup(up.Close)
	u, _ := url.Parse(up.URL)
	h := New(Options{
		Routes:       []Route{{Prefix: "/api/panel/", Upstream: u, Public: []string{"/api/panel/v1/dbadmin/"}}},
		Verifier:     auth.NewVerifier(secret, "xosting-auth", "xosting-api"),
		Limiter:      NewLimiter(600, 100),
		HeavyLimiter: NewLimiter(1, 1),
		IPLimiter:    NewLimiter(6000, 1000),
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
	}).Handler()

	if rec := req(h, "GET", "/api/panel/v1/dbadmin/abc", "", nil); rec.Code != 200 || got.path != "/v1/dbadmin/abc" {
		t.Fatalf("public GET: %d %q", rec.Code, got.path)
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/panel/v1/dbadmin/abc"},
		{"GET", "/api/panel/v1/accounts"},
		{"GET", "/api/panel/v1/dbadminx"},
	} {
		if rec := req(h, c.method, c.path, "", nil); rec.Code != 401 {
			t.Errorf("%s %s without a token: %d", c.method, c.path, rec.Code)
		}
	}
}
