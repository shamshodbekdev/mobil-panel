// Package dbadmin signs a hosting user into phpMyAdmin without a password.
//
// ISPmanager knows each database user's password and hands it out, to a
// session of the hosting user, as a form that posts to phpMyAdmin. Instead of
// sending that form (and the password) to the phone, the panel signs in on
// the server side and gives the phone only phpMyAdmin's session cookies:
//
//  1. a one-time ISPmanager key for the user (session.newkey) becomes a session;
//  2. that session asks ISPmanager's dbadmin for the database user's sign-in;
//  3. the panel signs in to phpMyAdmin with it, as a browser would (with the
//     login form's CSRF token), and keeps the cookies phpMyAdmin sets;
//  4. the ISPmanager session is closed.
package dbadmin

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Admin is the part of the ISPmanager client used to create a one-time key.
type Admin interface {
	Do(ctx context.Context, fn, user string, params url.Values) error
}

// Options configure an Opener.
type Options struct {
	ISPURL    string // https://isp.example.com:1500
	VerifyISP bool
	// PMAURL is phpMyAdmin as the phone reaches it, ending in "/": https://m.example.com/dbadmin/
	PMAURL    string
	Admin     Admin
	Transport http.RoundTripper // tests
}

// Opener signs users into phpMyAdmin.
type Opener struct {
	isp   *url.URL
	pma   *url.URL
	admin Admin
	http  *http.Client
}

// New returns an Opener.
func New(opt Options) (*Opener, error) {
	isp, err := url.Parse(strings.TrimRight(opt.ISPURL, "/"))
	if err != nil || isp.Host == "" {
		return nil, fmt.Errorf("dbadmin: bad ISPmanager URL")
	}
	pma, err := url.Parse(opt.PMAURL)
	if err != nil || pma.Scheme != "https" || !strings.HasSuffix(pma.Path, "/") {
		return nil, fmt.Errorf("dbadmin: phpMyAdmin URL must be https and end in /")
	}
	rt := opt.Transport
	if rt == nil {
		strict := http.DefaultTransport.(*http.Transport).Clone()
		strict.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		lax := strict.Clone()
		lax.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !opt.VerifyISP} //nolint:gosec // ISPmanager may run on its self-signed certificate; configurable
		rt = byHost{isp: isp.Host, ispRT: lax, other: strict}
	}
	return &Opener{
		isp: isp, pma: pma, admin: opt.Admin,
		http: &http.Client{
			Transport: rt,
			Timeout:   30 * time.Second,
			// redirects are read, not followed: the sign-in answers with one
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// byHost relaxes certificate checks for ISPmanager's host only; phpMyAdmin is checked.
type byHost struct {
	isp          string
	ispRT, other http.RoundTripper
}

func (b byHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == b.isp {
		return b.ispRT.RoundTrip(r)
	}
	return b.other.RoundTrip(r)
}

// ErrFailed means phpMyAdmin did not accept the sign-in.
var ErrFailed = errors.New("dbadmin: phpMyAdmin sign-in failed")

// Session is a phpMyAdmin sign-in: the cookies to set and where to go.
type Session struct {
	Cookies []*http.Cookie
	URL     string
}

// Open signs user's database user pair ("name->MySQL", as ISPmanager lists it)
// into phpMyAdmin and returns the session, opened on database db.
func (o *Opener) Open(ctx context.Context, user, pair, db string) (*Session, error) {
	sid, err := o.ispSession(ctx, user)
	if err != nil {
		return nil, err
	}
	creds, err := o.credentials(ctx, sid, pair)
	o.logout(sid)
	if err != nil {
		return nil, err
	}
	return o.signIn(ctx, creds, db)
}

func (o *Opener) ispURL(q url.Values, path string) string {
	u := *o.isp
	u.Path = path
	u.RawQuery = q.Encode()
	return u.String()
}

func (o *Opener) get(ctx context.Context, target string, jar *cookies) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, err
	}
	return o.do(req, jar)
}

func (o *Opener) do(req *http.Request, jar *cookies) (*http.Response, []byte, error) {
	req.Header.Set("User-Agent", "xosting-mobile-panel/1")
	if jar != nil {
		jar.addTo(req)
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("dbadmin: %s %s: %w", req.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, err
	}
	if jar != nil {
		jar.keep(resp.Cookies())
	}
	return resp, body, nil
}

// ispSession turns a one-time key into an ISPmanager session of user.
func (o *Opener) ispSession(ctx context.Context, user string) (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	key := hex.EncodeToString(buf)
	if err := o.admin.Do(ctx, "session.newkey", "", url.Values{"username": {user}, "key": {key}}); err != nil {
		return "", fmt.Errorf("dbadmin: session key: %w", err)
	}
	_, body, err := o.get(ctx, o.ispURL(url.Values{
		"func": {"auth"}, "username": {user}, "key": {key}, "out": {"json"},
	}, "/ispmgr"), nil)
	if err != nil {
		return "", err
	}
	var doc struct {
		Doc struct {
			Auth struct {
				ID string `json:"$id"`
			} `json:"auth"`
		} `json:"doc"`
	}
	if json.Unmarshal(body, &doc) != nil || doc.Doc.Auth.ID == "" {
		return "", fmt.Errorf("dbadmin: ISPmanager did not accept the session key")
	}
	return doc.Doc.Auth.ID, nil
}

func (o *Opener) logout(sid string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = o.get(ctx, o.ispURL(url.Values{"func": {"logon"}, "auth": {sid}}, "/ispmgr"), nil)
}

var (
	inputRE  = regexp.MustCompile(`<input\b[^>]*>`)
	attrRE   = regexp.MustCompile(`\b(name|value)\s*=\s*(?:'([^']*)'|"([^"]*)")`)
	signInAs = []string{"pma_username", "pma_password", "server"}
)

// inputs returns the name -> value of a page's <input> elements.
func inputs(page []byte) map[string]string {
	out := map[string]string{}
	for _, tag := range inputRE.FindAll(page, -1) {
		var name, value string
		for _, m := range attrRE.FindAllSubmatch(tag, -1) {
			v := html.UnescapeString(string(m[2]) + string(m[3]))
			if string(m[1]) == "name" {
				name = v
			} else {
				value = v
			}
		}
		if name != "" {
			if _, seen := out[name]; !seen {
				out[name] = value
			}
		}
	}
	return out
}

// credentials asks ISPmanager for the database user's phpMyAdmin sign-in.
func (o *Opener) credentials(ctx context.Context, sid, pair string) (url.Values, error) {
	_, body, err := o.get(ctx, o.ispURL(url.Values{"auth": {sid}, "elid": {pair}, "plid": {""}}, "/mancgi/dbadmin"), nil)
	if err != nil {
		return nil, err
	}
	in := inputs(body)
	creds := url.Values{}
	for _, k := range signInAs {
		if in[k] == "" {
			return nil, fmt.Errorf("dbadmin: ISPmanager gave no sign-in for the database")
		}
		creds.Set(k, in[k])
	}
	return creds, nil
}

// signIn signs in to phpMyAdmin as a browser does: the login form first, for
// its CSRF token and session cookie, then the form posted back.
func (o *Opener) signIn(ctx context.Context, creds url.Values, db string) (*Session, error) {
	jar := &cookies{}
	login := o.pma.ResolveReference(&url.URL{Path: "index.php"})
	_, page, err := o.get(ctx, login.String(), jar)
	if err != nil {
		return nil, err
	}
	form := inputs(page)
	if form["token"] == "" {
		return nil, fmt.Errorf("dbadmin: phpMyAdmin login page has no token")
	}
	creds.Set("token", form["token"])
	if v := form["set_session"]; v != "" {
		creds.Set("set_session", v)
	}
	post := *login
	post.RawQuery = "route=/"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, post.String(), strings.NewReader(creds.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _, err := o.do(req, jar)
	if err != nil {
		return nil, err
	}
	// a successful sign-in redirects and sets the auth cookie; a failed one shows the form again
	if resp.StatusCode != http.StatusFound || !jar.has("pmaAuth-") {
		return nil, ErrFailed
	}
	open := *login
	open.RawQuery = url.Values{"route": {"/database/structure"}, "db": {db}}.Encode()
	return &Session{Cookies: jar.list(), URL: open.String()}, nil
}

// cookies keeps the cookies of one host, with their attributes, in arrival order.
type cookies struct{ all []*http.Cookie }

func (c *cookies) keep(set []*http.Cookie) {
	for _, nc := range set {
		replaced := false
		for i, old := range c.all {
			if old.Name == nc.Name && old.Path == nc.Path {
				c.all[i], replaced = nc, true
			}
		}
		if !replaced {
			c.all = append(c.all, nc)
		}
	}
}

func (c *cookies) addTo(r *http.Request) {
	for _, ck := range c.all {
		if ck.MaxAge < 0 || ck.Value == "deleted" {
			continue
		}
		r.AddCookie(&http.Cookie{Name: ck.Name, Value: ck.Value})
	}
}

func (c *cookies) has(part string) bool {
	for _, ck := range c.all {
		if strings.Contains(ck.Name, part) && ck.MaxAge >= 0 && ck.Value != "" && ck.Value != "deleted" {
			return true
		}
	}
	return false
}

func (c *cookies) list() []*http.Cookie {
	out := make([]*http.Cookie, 0, len(c.all))
	for _, ck := range c.all {
		cp := *ck
		cp.Domain = "" // host-only: the panel's own host serves phpMyAdmin
		cp.Raw, cp.Unparsed = "", nil
		out = append(out, &cp)
	}
	return out
}
