// Package ispmgr is a client for the ISPmanager 6 API.
//
// The panel authenticates as the ISPmanager administrator and runs every
// customer action with su=<user>, so ISPmanager itself applies the customer's
// permissions and limits: an action the customer could not perform in the
// ISPmanager UI fails here too. Customer passwords are never stored or needed.
package ispmgr

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Options configure a Client.
type Options struct {
	BaseURL   string // https://panel.example.com:1500
	Username  string
	Password  string
	VerifyTLS bool
	Timeout   time.Duration
	// MaxConcurrent caps parallel requests: ISPmanager serialises much of its work and
	// a burst from many phones should queue here rather than pile up in the panel.
	MaxConcurrent int
	Logger        *slog.Logger
	Transport     http.RoundTripper // tests
}

// Client talks to one ISPmanager instance.
type Client struct {
	endpoint string
	authinfo string
	http     *http.Client
	sem      chan struct{}
	log      *slog.Logger
}

// New returns a Client.
func New(opt Options) *Client {
	if opt.Timeout == 0 {
		opt.Timeout = 30 * time.Second
	}
	if opt.MaxConcurrent <= 0 {
		opt.MaxConcurrent = 8
	}
	if opt.Logger == nil {
		opt.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	rt := opt.Transport
	if rt == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !opt.VerifyTLS} //nolint:gosec // the panel may use its self-signed IP certificate; configurable
		t.MaxIdleConnsPerHost = opt.MaxConcurrent
		rt = t
	}
	return &Client{
		endpoint: strings.TrimRight(opt.BaseURL, "/") + "/ispmgr",
		authinfo: opt.Username + ":" + opt.Password,
		http:     &http.Client{Transport: rt, Timeout: 0}, // per-call deadlines come from ctx
		sem:      make(chan struct{}, opt.MaxConcurrent),
		log:      opt.Logger,
	}
}

var validUser = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// ErrUnavailable means ISPmanager could not be reached or answered with a server error.
var ErrUnavailable = errors.New("ispmanager unavailable")

// Error is an error reported by ISPmanager in its response document.
type Error struct {
	Type    string // "exists", "access", "value", "missed"...
	Object  string
	Message string
}

func (e *Error) Error() string { return "ispmanager: " + e.Type + ": " + e.Message }

// IsType reports whether err is an ISPmanager error of the given type.
func IsType(err error, typ string) bool {
	var e *Error
	return errors.As(err, &e) && e.Type == typ
}

func (c *Client) acquire(ctx context.Context) error {
	select {
	case c.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
	}
}

func (c *Client) release() { <-c.sem }

func (c *Client) form(fn, user string, params url.Values, out string) (url.Values, error) {
	if user != "" && !validUser.MatchString(user) {
		return nil, fmt.Errorf("ispmgr: invalid user name %q", user)
	}
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	form.Set("authinfo", c.authinfo)
	form.Set("func", fn)
	form.Set("lang", "en") // messages are mapped to stable codes; English is the stable source
	if out != "" {
		form.Set("out", out)
	}
	if user != "" {
		form.Set("su", user)
	}
	return form, nil
}

func (c *Client) post(ctx context.Context, form url.Values) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "xosting-mobile-panel/1")
	resp, err := c.http.Do(req)
	if err != nil {
		// the error text holds the URL only (credentials travel in the body)
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if resp.StatusCode >= 500 {
		resp.Body.Close()
		return nil, fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	return resp, nil
}

// Call runs fn as user ("" = as the administrator) and returns the response document.
func (c *Client) Call(ctx context.Context, fn, user string, params url.Values) (Doc, error) {
	form, err := c.form(fn, user, params, "json")
	if err != nil {
		return nil, err
	}
	if err := c.acquire(ctx); err != nil {
		return nil, err
	}
	defer c.release()

	start := time.Now()
	resp, err := c.post(ctx, form)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var envelope struct {
		Doc Doc `json:"doc"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("%w: undecodable response: %v", ErrUnavailable, err)
	}
	if e := envelope.Doc.err(); e != nil {
		c.log.LogAttrs(ctx, slog.LevelDebug, "ispmanager error",
			slog.String("func", fn), slog.String("type", e.Type), slog.String("object", e.Object))
		return nil, e
	}
	c.log.LogAttrs(ctx, slog.LevelDebug, "ispmanager call",
		slog.String("func", fn), slog.Duration("took", time.Since(start)))
	return envelope.Doc, nil
}

// UserSession opens an ISPmanager session of user for the browser-only parts of
// ISPmanager (dbadmin). It is the administrator's su, not a sign-in: ISPmanager
// does not log it as the user's last login, so the user is not warned about a
// "login" from the panel's own address the next time they sign in.
// The caller closes it with func=logon.
func (c *Client) UserSession(ctx context.Context, user string) (string, error) {
	if !validUser.MatchString(user) {
		return "", fmt.Errorf("ispmgr: invalid user name %q", user)
	}
	doc, err := c.Call(ctx, "su", "", url.Values{"elid": {user}})
	if err != nil {
		return "", err
	}
	var auth struct {
		ID string `json:"$id"`
	}
	if json.Unmarshal(doc["auth"], &auth) != nil || auth.ID == "" {
		return "", fmt.Errorf("%w: su gave no session", ErrUnavailable)
	}
	return auth.ID, nil
}

// Do is Call for actions (sok=ok) whose response body is not needed.
func (c *Client) Do(ctx context.Context, fn, user string, params url.Values) error {
	p := url.Values{}
	for k, v := range params {
		p[k] = v
	}
	p.Set("sok", "ok")
	_, err := c.Call(ctx, fn, user, p)
	return err
}

// List runs a list function and returns its rows.
func (c *Client) List(ctx context.Context, fn, user string, params url.Values) ([]Row, error) {
	doc, err := c.Call(ctx, fn, user, params)
	if err != nil {
		return nil, err
	}
	return doc.Rows(), nil
}

// Stream is a binary response (file download).
type Stream struct {
	Body          io.ReadCloser
	ContentType   string
	ContentLength int64
	FileName      string
}

// Download runs fn without out=json and streams the binary answer. A JSON answer
// means ISPmanager refused (it reports errors as a document).
func (c *Client) Download(ctx context.Context, fn, user string, params url.Values) (*Stream, error) {
	form, err := c.form(fn, user, params, "")
	if err != nil {
		return nil, err
	}
	if err := c.acquire(ctx); err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, form)
	if err != nil {
		c.release()
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/xml") || strings.HasPrefix(ct, "text/html") {
		defer resp.Body.Close()
		defer c.release()
		var envelope struct {
			Doc Doc `json:"doc"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&envelope)
		if e := envelope.Doc.err(); e != nil {
			return nil, e
		}
		return nil, &Error{Type: "value", Message: "the file cannot be downloaded"}
	}
	name := ""
	if _, p, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		name = p["filename"]
	}
	return &Stream{
		Body:          &releasingBody{ReadCloser: resp.Body, release: c.release},
		ContentType:   ct,
		ContentLength: resp.ContentLength,
		FileName:      name,
	}, nil
}

type releasingBody struct {
	io.ReadCloser
	release func()
	done    bool
}

func (b *releasingBody) Close() error {
	err := b.ReadCloser.Close()
	if !b.done {
		b.done = true
		b.release()
	}
	return err
}
