// Package auth verifies the platform's access tokens.
//
// Tokens are issued by auth-service (HS256, short-lived). Services never see the
// refresh token: the browser keeps it in an HttpOnly cookie on the auth endpoints and
// sends only the access token here.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// Principal is the authenticated caller.
type Principal struct {
	UserID        string
	Email         string
	Role          string
	Staff         bool
	EmailVerified bool
	// Token is the raw access token, forwarded to platform services that must apply
	// their own ownership rules for the same caller.
	Token string
}

type claims struct {
	TokenType     string `json:"token_type"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	IsStaff       bool   `json:"is_staff"`
	EmailVerified bool   `json:"email_verified"`
	jwt.RegisteredClaims
}

// Verifier checks signature, issuer, audience, expiry and token type.
type Verifier struct {
	key      []byte
	issuer   string
	audience string
	leeway   time.Duration
	now      func() time.Time
}

// NewVerifier returns a Verifier for HS256 tokens.
func NewVerifier(secret, issuer, audience string) *Verifier {
	return &Verifier{key: []byte(secret), issuer: issuer, audience: audience, leeway: 10 * time.Second, now: time.Now}
}

// ErrInvalidToken covers every reason a token is refused; the reason is not exposed.
var ErrInvalidToken = errors.New("invalid token")

// Verify parses and validates a raw token.
func (v *Verifier) Verify(raw string) (*Principal, error) {
	var c claims
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(v.leeway),
		jwt.WithTimeFunc(v.now),
	)
	if _, err := parser.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return v.key, nil }); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if c.TokenType != "access" {
		return nil, fmt.Errorf("%w: token_type %q", ErrInvalidToken, c.TokenType)
	}
	if c.Subject == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	return &Principal{
		UserID:        c.Subject,
		Email:         c.Email,
		Role:          c.Role,
		Staff:         c.IsStaff,
		EmailVerified: c.EmailVerified,
		Token:         raw,
	}, nil
}

type ctxKey struct{}

// FromContext returns the caller set by Middleware.
func FromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(*Principal)
	return p, ok
}

// WithPrincipal stores p in ctx (tests and internal calls).
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// BearerToken extracts the token from an Authorization header.
func BearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// Middleware rejects requests without a valid access token.
func Middleware(v *Verifier) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := BearerToken(r)
			if raw == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="xosting"`)
				httpx.JSON(w, http.StatusUnauthorized, map[string]any{"error": httpx.ErrUnauthorized})
				return
			}
			p, err := v.Verify(raw)
			if err != nil {
				w.Header().Set("WWW-Authenticate", `Bearer realm="xosting", error="invalid_token"`)
				e := httpx.NewError(http.StatusUnauthorized, "token_not_valid", "The access token is invalid or expired.")
				httpx.JSON(w, e.Status, map[string]any{"error": e})
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}
