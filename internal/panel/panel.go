// Package panel is the mobile panel's API.
//
// Every route under /v1/accounts/{account} first resolves the hosting account
// through hosting-service and checks it belongs to the caller. Actions then run
// in ISPmanager as that account's panel user (su), and file operations run in
// fsagent as the same system user, so neither path can reach another customer.
package panel

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/audit"
	"github.com/shamshodbekdev/mobil-panel/internal/fsclient"
	"github.com/shamshodbekdev/mobil-panel/internal/hosting"
	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// ISP is the part of the ISPmanager client the panel uses.
type ISP interface {
	Call(ctx context.Context, fn, user string, params url.Values) (ispmgr.Doc, error)
	Do(ctx context.Context, fn, user string, params url.Values) error
	List(ctx context.Context, fn, user string, params url.Values) ([]ispmgr.Row, error)
}

// Accounts resolves the caller's hosting accounts.
type Accounts interface {
	List(ctx context.Context, p *auth.Principal) ([]hosting.Account, error)
	Get(ctx context.Context, p *auth.Principal, id string) (*hosting.Account, error)
}

// Files is the fsagent client.
type Files interface {
	List(ctx context.Context, user, p string) (*fsclient.Listing, error)
	Stat(ctx context.Context, user, p string) (*fsclient.Entry, error)
	ReadText(ctx context.Context, user, p string) (*fsclient.Text, error)
	Download(ctx context.Context, user, p string) (*http.Response, error)
	Write(ctx context.Context, user, p string, body io.Reader, size int64, overwrite bool) (int64, error)
	Mkdir(ctx context.Context, user, p string, parents bool) error
	Rename(ctx context.Context, user, from, to string) error
	Copy(ctx context.Context, user, from, to string) error
	Delete(ctx context.Context, user string, paths []string) ([]fsclient.Result, error)
	Chmod(ctx context.Context, user, p, mode string) error
	Zip(ctx context.Context, user string, paths []string, dest string) (string, error)
	Extract(ctx context.Context, user, archive, dest string, overwrite bool) (int, error)
}

// Deps are the panel's collaborators.
type Deps struct {
	ISP       ISP
	Accounts  Accounts
	Files     Files
	Audit     audit.Publisher
	Verifier  *auth.Verifier
	Log       *slog.Logger
	MaxUpload int64
	// TrustedProxies are the networks whose X-Forwarded-For is believed (the gateway).
	TrustedProxies []*net.IPNet
	// DBAdmin opens phpMyAdmin signed in; nil turns the feature off.
	DBAdmin DBAdmin
	// DNS checks names before a certificate is ordered (nil = the system resolver).
	DNS Resolver
	// SSLPoll is how often an order is checked to turn on the HTTPS redirect (0 = 30 s).
	SSLPoll time.Duration
}

// maxJSONBody fits the largest editable file with JSON escaping.
const maxJSONBody = 8 << 20

// Server is the panel API.
type Server struct {
	Deps
	mux     *http.ServeMux
	tickets *tickets
	// ordering holds "user/site" while a Let's Encrypt order is being placed
	ordering sync.Map
}

// New wires the routes.
func New(d Deps) *Server {
	if d.Audit == nil {
		d.Audit = audit.Nop{}
	}
	s := &Server{Deps: d, mux: http.NewServeMux(), tickets: newTickets()}

	s.mux.HandleFunc("GET /healthz", httpx.Health)
	// a one-time link opened by the browser itself: the ticket is the credential
	s.mux.HandleFunc("GET /v1/dbadmin/{ticket}", s.dbAdminOpen)
	s.handle("GET /v1/accounts", s.listAccounts, false)

	acc := func(pattern string, h httpx.Handler) { s.handle(pattern, h, true) }
	acc("GET /v1/accounts/{account}", s.accountOverview)

	acc("GET /v1/accounts/{account}/files", s.fileList)
	acc("GET /v1/accounts/{account}/files/stat", s.fileStat)
	acc("GET /v1/accounts/{account}/files/content", s.fileRead)
	acc("PUT /v1/accounts/{account}/files/content", s.fileSave)
	acc("GET /v1/accounts/{account}/files/download", s.fileDownload)
	acc("PUT /v1/accounts/{account}/files/upload", s.fileUpload)
	acc("POST /v1/accounts/{account}/files/mkdir", s.fileMkdir)
	acc("POST /v1/accounts/{account}/files/rename", s.fileRename)
	acc("POST /v1/accounts/{account}/files/copy", s.fileCopy)
	acc("POST /v1/accounts/{account}/files/delete", s.fileDelete)
	acc("POST /v1/accounts/{account}/files/chmod", s.fileChmod)
	acc("POST /v1/accounts/{account}/files/zip", s.fileZip)
	acc("POST /v1/accounts/{account}/files/extract", s.fileExtract)

	acc("GET /v1/accounts/{account}/sites", s.siteList)
	acc("POST /v1/accounts/{account}/sites", s.siteCreate)
	acc("GET /v1/accounts/{account}/sites/{site}", s.siteGet)
	acc("PATCH /v1/accounts/{account}/sites/{site}", s.siteUpdate)
	acc("DELETE /v1/accounts/{account}/sites/{site}", s.siteDelete)
	acc("POST /v1/accounts/{account}/sites/{site}/ssl", s.siteIssueSSL)
	acc("POST /v1/accounts/{account}/sites/{site}/suspend", s.siteSuspend)
	acc("POST /v1/accounts/{account}/sites/{site}/resume", s.siteResume)

	acc("GET /v1/accounts/{account}/databases", s.dbList)
	acc("POST /v1/accounts/{account}/databases", s.dbCreate)
	acc("DELETE /v1/accounts/{account}/databases/{db}", s.dbDelete)
	acc("POST /v1/accounts/{account}/databases/{db}/password", s.dbPassword)
	acc("POST /v1/accounts/{account}/databases/{db}/phpmyadmin", s.dbAdminLink)

	acc("GET /v1/accounts/{account}/ssl", s.sslOverview)
	acc("POST /v1/accounts/{account}/ssl/letsencrypt", s.sslLetsEncrypt)
	acc("POST /v1/accounts/{account}/ssl/certificates", s.sslUpload)
	acc("POST /v1/accounts/{account}/ssl/certificates/{cert}/assign", s.sslAssign)
	acc("DELETE /v1/accounts/{account}/ssl/certificates/{cert}", s.sslDelete)

	acc("GET /v1/accounts/{account}/ftp", s.ftpList)
	acc("POST /v1/accounts/{account}/ftp", s.ftpCreate)
	acc("DELETE /v1/accounts/{account}/ftp/{name}", s.ftpDelete)
	acc("POST /v1/accounts/{account}/ftp/{name}/password", s.ftpPassword)

	acc("GET /v1/accounts/{account}/cron", s.cronList)
	acc("POST /v1/accounts/{account}/cron", s.cronCreate)
	acc("PATCH /v1/accounts/{account}/cron/{id}", s.cronUpdate)
	acc("DELETE /v1/accounts/{account}/cron/{id}", s.cronDelete)

	acc("GET /v1/accounts/{account}/mail/domains", s.mailDomainList)
	acc("POST /v1/accounts/{account}/mail/domains", s.mailDomainCreate)
	acc("DELETE /v1/accounts/{account}/mail/domains/{domain}", s.mailDomainDelete)
	acc("GET /v1/accounts/{account}/mail/boxes", s.mailboxList)
	acc("POST /v1/accounts/{account}/mail/boxes", s.mailboxCreate)
	acc("DELETE /v1/accounts/{account}/mail/boxes/{address}", s.mailboxDelete)
	acc("POST /v1/accounts/{account}/mail/boxes/{address}/password", s.mailboxPassword)

	acc("GET /v1/accounts/{account}/usage", s.usage)
	return s
}

func (s *Server) handle(pattern string, h httpx.Handler, withAccount bool) {
	if withAccount {
		h = s.withAccount(h)
	}
	var hh http.Handler = httpx.Adapt(s.Log, h)
	if !strings.HasSuffix(pattern, "/files/upload") { // uploads stream and have their own limit
		hh = httpx.MaxBody(maxJSONBody)(hh)
	}
	s.mux.Handle(pattern, auth.Middleware(s.Verifier)(hh))
}

// Handler returns the panel with the platform middleware.
func (s *Server) Handler() http.Handler {
	return httpx.Chain(s.mux,
		httpx.RequestID,
		httpx.Recover(s.Log),
		httpx.AccessLog(s.Log),
		httpx.SecureHeaders,
	)
}
