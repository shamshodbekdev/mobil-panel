package panel

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"sync"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/dbadmin"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// DBAdmin signs a database user into phpMyAdmin (see package dbadmin).
type DBAdmin interface {
	Open(ctx context.Context, user, pair, db string) (*dbadmin.Session, error)
}

// ticketTTL is how long a phpMyAdmin link works: it is opened right away.
const ticketTTL = time.Minute

type ticket struct {
	account, user, pair, db string
	expires                 time.Time
}

// tickets are single-use phpMyAdmin links. They live in this process: the
// phone opens the link a moment after asking for it, and a lost one (restart)
// is simply asked for again.
type tickets struct {
	mu  sync.Mutex
	all map[string]ticket
	now func() time.Time
}

func newTickets() *tickets { return &tickets{all: map[string]ticket{}, now: time.Now} }

func (t *tickets) issue(tk ticket) string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	id := base64.RawURLEncoding.EncodeToString(buf)
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for k, v := range t.all {
		if now.After(v.expires) {
			delete(t.all, k)
		}
	}
	tk.expires = now.Add(ticketTTL)
	t.all[id] = tk
	return id
}

func (t *tickets) take(id string) (ticket, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, ok := t.all[id]
	delete(t.all, id)
	return tk, ok && !t.now().After(tk.expires)
}

// dbAdminLink returns a one-time link that opens phpMyAdmin signed in as the
// database's user. The link carries no password; it works once, for a minute.
func (s *Server) dbAdminLink(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	if s.DBAdmin == nil {
		return httpx.NewError(http.StatusServiceUnavailable, "not_configured", "phpMyAdmin is not available.")
	}
	name, pair, err := s.dbPair(r, a.PanelUser)
	if err != nil {
		return err
	}
	id := s.tickets.issue(ticket{account: a.ID, user: a.PanelUser, pair: pair, db: name})
	_ = s.record(r, "db.phpmyadmin", name, nil)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"url": "/api/panel/v1/dbadmin/" + id, "expires_in": int(ticketTTL.Seconds())})
	return nil
}

// dbAdminOpen redeems a link: it signs in to phpMyAdmin on the server and sends
// the browser there with phpMyAdmin's cookies. Reached without a token (it is a
// plain navigation), so the ticket is the only credential.
func (s *Server) dbAdminOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	tk, ok := s.tickets.take(r.PathValue("ticket"))
	if !ok {
		http.Redirect(w, r, "/?dbadmin=expired", http.StatusSeeOther)
		return
	}
	back := "/a/" + tk.account + "/databases?dbadmin="
	if s.DBAdmin == nil {
		http.Redirect(w, r, back+"failed", http.StatusSeeOther)
		return
	}
	sess, err := s.DBAdmin.Open(r.Context(), tk.user, tk.pair, tk.db)
	if err != nil {
		s.Log.Warn("phpmyadmin sign-in failed", "panel_user", tk.user, "error", err)
		http.Redirect(w, r, back+"failed", http.StatusSeeOther)
		return
	}
	for _, c := range sess.Cookies {
		http.SetCookie(w, c)
	}
	http.Redirect(w, r, sess.URL, http.StatusSeeOther)
}
