package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	secret   = "test-secret-test-secret-test-secret"
	issuer   = "xosting-auth"
	audience = "xosting-api"
)

func token(t *testing.T, mutate func(jwt.MapClaims), method jwt.SigningMethod, key any) string {
	t.Helper()
	c := jwt.MapClaims{
		"sub":            "8d3f0c1e-2e51-40e7-8402-26e7ad467910",
		"token_type":     "access",
		"iss":            issuer,
		"aud":            audience,
		"exp":            time.Now().Add(5 * time.Minute).Unix(),
		"iat":            time.Now().Unix(),
		"email":          "vali@mail.uz",
		"role":           "customer",
		"is_staff":       false,
		"email_verified": true,
	}
	if mutate != nil {
		mutate(c)
	}
	s, err := jwt.NewWithClaims(method, c).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerifyAcceptsAValidAccessToken(t *testing.T) {
	raw := token(t, nil, jwt.SigningMethodHS256, []byte(secret))
	p, err := NewVerifier(secret, issuer, audience).Verify(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.UserID == "" || p.Email != "vali@mail.uz" || p.Staff || !p.EmailVerified || p.Token != raw {
		t.Fatalf("principal = %+v", p)
	}
}

func TestVerifyRefusesBadTokens(t *testing.T) {
	v := NewVerifier(secret, issuer, audience)
	cases := map[string]string{
		"refresh token":  token(t, func(c jwt.MapClaims) { c["token_type"] = "refresh" }, jwt.SigningMethodHS256, []byte(secret)),
		"expired":        token(t, func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, jwt.SigningMethodHS256, []byte(secret)),
		"no expiry":      token(t, func(c jwt.MapClaims) { delete(c, "exp") }, jwt.SigningMethodHS256, []byte(secret)),
		"other issuer":   token(t, func(c jwt.MapClaims) { c["iss"] = "evil" }, jwt.SigningMethodHS256, []byte(secret)),
		"other audience": token(t, func(c jwt.MapClaims) { c["aud"] = "other" }, jwt.SigningMethodHS256, []byte(secret)),
		"no subject":     token(t, func(c jwt.MapClaims) { delete(c, "sub") }, jwt.SigningMethodHS256, []byte(secret)),
		"wrong key":      token(t, nil, jwt.SigningMethodHS256, []byte("another-secret-another-secret-123")),
		"alg none":       token(t, nil, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType),
		"HS512":          token(t, nil, jwt.SigningMethodHS512, []byte(secret)),
		"garbage":        "not.a.token",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := v.Verify(raw); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestMiddleware(t *testing.T) {
	v := NewVerifier(secret, issuer, audience)
	var got *Principal
	h := Middleware(v)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = FromContext(r.Context())
	}))

	for _, header := range []string{"", "Basic abc", "Bearer nope"} {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("%q: status %d", header, rec.Code)
		}
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "bearer "+token(t, nil, jwt.SigningMethodHS256, []byte(secret)))
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got == nil || got.Role != "customer" {
		t.Fatalf("principal not set: %+v", got)
	}
}
