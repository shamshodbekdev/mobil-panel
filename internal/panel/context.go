package panel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/shamshodbekdev/mobil-panel/internal/audit"
	"github.com/shamshodbekdev/mobil-panel/internal/fsclient"
	"github.com/shamshodbekdev/mobil-panel/internal/hosting"
	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

type accountKey struct{}

// account returns the hosting account resolved by withAccount.
func account(ctx context.Context) *hosting.Account {
	a, _ := ctx.Value(accountKey{}).(*hosting.Account)
	return a
}

// withAccount resolves {account} for the caller. Another customer's account and
// a missing one look the same: 404.
func (s *Server) withAccount(next func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		p, _ := auth.FromContext(r.Context())
		acc, err := s.Accounts.Get(r.Context(), p, r.PathValue("account"))
		switch {
		case errors.Is(err, hosting.ErrNotFound):
			return httpx.NewError(http.StatusNotFound, "account_not_found", "Hosting account not found.")
		case err != nil:
			return httpx.ErrUnavailable.WithCause(err)
		}
		return next(w, r.WithContext(context.WithValue(r.Context(), accountKey{}, acc)))
	}
}

// ErrSuspended blocks changes to a suspended account; reading stays possible.
var ErrSuspended = httpx.NewError(http.StatusConflict, "account_suspended",
	"This hosting account is suspended. Pay the invoice to make changes.")

// writable returns the account for a change, refusing suspended accounts.
func writable(r *http.Request) (*hosting.Account, error) {
	a := account(r.Context())
	if !a.Active() {
		return nil, ErrSuspended
	}
	return a, nil
}

// ispError turns an ISPmanager error into an API error the app can show.
func ispError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ispmgr.ErrUnavailable) {
		return httpx.NewError(http.StatusBadGateway, "panel_unavailable",
			"The hosting control panel is not responding. Try again in a minute.").WithCause(err)
	}
	var e *ispmgr.Error
	if !errors.As(err, &e) {
		return err
	}
	msg := strings.TrimSpace(e.Message)
	switch e.Type {
	case "exists":
		return httpx.NewError(http.StatusConflict, "exists", msg).WithCause(err)
	case "missed":
		return httpx.NewError(http.StatusNotFound, "not_found", msg).WithCause(err)
	case "access":
		return httpx.NewError(http.StatusForbidden, "forbidden", msg).WithCause(err)
	case "limit", "license":
		return httpx.NewError(http.StatusConflict, "limit_reached", msg).WithCause(err)
	case "value", "empty", "range", "invalid":
		field := e.Object
		if field == "" {
			field = "request"
		}
		return httpx.NewError(http.StatusBadRequest, "validation_error", "Some fields are invalid.").
			WithDetails(map[string]any{field: msg}).WithCause(err)
	}
	return httpx.NewError(http.StatusUnprocessableEntity, "panel_error", msg).WithCause(err)
}

// clientIP is the caller's address: X-Forwarded-For only from a trusted proxy.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	trusted := false
	for _, n := range s.TrustedProxies {
		if ip != nil && n.Contains(ip) {
			trusted = true
			break
		}
	}
	if trusted {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if c := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); c != nil {
				return c.String()
			}
		}
	}
	return host
}

// record publishes the outcome of a change and returns err unchanged.
func (s *Server) record(r *http.Request, action, target string, err error) error {
	p, _ := auth.FromContext(r.Context())
	a := account(r.Context())
	e := audit.Event{
		Action:    action,
		Target:    target,
		OK:        err == nil,
		RequestID: r.Header.Get(httpx.RequestIDHeader),
		IP:        s.clientIP(r),
	}
	if p != nil {
		e.UserID = p.UserID
	}
	if a != nil {
		e.AccountID, e.PanelUser = a.ID, a.PanelUser
	}
	if err != nil {
		e.ErrorCode = httpx.AsError(err).Code
	}
	s.Audit.Publish(r.Context(), e)
	return err
}

// fileErr leaves fsagent API errors as they are: they already carry stable codes.
func fileErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, fsclient.ErrUnavailable) {
		return httpx.ErrUnavailable.WithCause(err)
	}
	return err
}

func principal(r *http.Request) (*auth.Principal, bool) { return auth.FromContext(r.Context()) }
