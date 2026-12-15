package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/shamshodbekdev/mobil-panel/internal/audit"
	"github.com/shamshodbekdev/mobil-panel/internal/dbadmin"
	"github.com/shamshodbekdev/mobil-panel/internal/fsclient"
	"github.com/shamshodbekdev/mobil-panel/internal/hosting"
	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
)

const (
	secret    = "panel-test-secret-panel-test-secret"
	me        = "11111111-1111-1111-1111-111111111111"
	active    = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	suspended = "dddddddd-dddd-dddd-dddd-dddddddddddd"
)

// ---------------------------------------------------------------- fakes ---

type call struct {
	fn, user string
	params   url.Values
}

type fakeISP struct {
	mu    sync.Mutex
	calls []call
	docs  map[string]string // fn -> JSON doc body
	rows  map[string][]ispmgr.Row
	fail  map[string]error
}

func (f *fakeISP) record(fn, user string, p url.Values) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{fn, user, p})
	return f.fail[fn]
}

func (f *fakeISP) Call(_ context.Context, fn, user string, p url.Values) (ispmgr.Doc, error) {
	if err := f.record(fn, user, p); err != nil {
		return nil, err
	}
	var d ispmgr.Doc
	body := f.docs[fn]
	if body == "" {
		body = "{}"
	}
	_ = json.Unmarshal([]byte(body), &d)
	return d, nil
}

func (f *fakeISP) Do(ctx context.Context, fn, user string, p url.Values) error {
	_, err := f.Call(ctx, fn, user, p)
	return err
}

func (f *fakeISP) List(_ context.Context, fn, user string, p url.Values) ([]ispmgr.Row, error) {
	if err := f.record(fn, user, p); err != nil {
		return nil, err
	}
	return f.rows[fn], nil
}

func (f *fakeISP) last(fn string) *call {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].fn == fn {
			return &f.calls[i]
		}
	}
	return nil
}

type fakeAccounts struct{}

func (fakeAccounts) List(context.Context, *auth.Principal) ([]hosting.Account, error) {
	return []hosting.Account{{ID: active, UserID: me, PanelUser: "uxs1a2b3c", Status: "active"}}, nil
}

func (fakeAccounts) Get(_ context.Context, p *auth.Principal, id string) (*hosting.Account, error) {
	if p.UserID != me {
		return nil, hosting.ErrNotFound
	}
	switch id {
	case active:
		free := "xs7.xosting.net"
		return &hosting.Account{ID: active, UserID: me, PanelUser: "uxs1a2b3c", Status: "active", Domain: "xs7.xosting.net", FreeSubdomain: &free}, nil
	case suspended:
		return &hosting.Account{ID: suspended, UserID: me, PanelUser: "uxs5u5p3d", Status: "suspended"}, nil
	}
	return nil, hosting.ErrNotFound
}

type fakeFiles struct {
	fsclient.Client // unused methods panic if called
	user            string
	written         string
}

func (f *fakeFiles) List(_ context.Context, user, p string) (*fsclient.Listing, error) {
	f.user = user
	return &fsclient.Listing{Path: "/" + strings.Trim(p, "/"), Entries: []fsclient.Entry{{Name: "www", Type: "dir"}}}, nil
}

func (f *fakeFiles) Write(_ context.Context, user, _ string, body io.Reader, _ int64, _ bool) (int64, error) {
	f.user = user
	b, err := io.ReadAll(body)
	f.written = string(b)
	return int64(len(b)), err
}

type fakeAudit struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *fakeAudit) Publish(_ context.Context, e audit.Event) {
	a.mu.Lock()
	a.events = append(a.events, e)
	a.mu.Unlock()
}

// --------------------------------------------------------------- harness ---

type harness struct {
	t     *testing.T
	isp   *fakeISP
	files *fakeFiles
	audit *fakeAudit
	h     http.Handler
	token string
}

func newHarness(t *testing.T) *harness {
	isp := &fakeISP{docs: map[string]string{}, rows: map[string][]ispmgr.Row{}, fail: map[string]error{}}
	files := &fakeFiles{}
	au := &fakeAudit{}
	s := New(Deps{
		ISP: isp, Accounts: fakeAccounts{}, Files: files, Audit: au,
		Verifier:  auth.NewVerifier(secret, "xosting-auth", "xosting-api"),
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		MaxUpload: 1 << 20,
	})
	return &harness{t: t, isp: isp, files: files, audit: au, h: s.Handler(), token: token(t, me)}
}

func token(t *testing.T, sub string) string {
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": sub, "token_type": "access", "iss": "xosting-auth", "aud": "xosting-api",
		"exp": time.Now().Add(time.Minute).Unix(), "email": "vali@mail.uz",
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (h *harness) do(method, path string, body any) *httptest.ResponseRecorder {
	h.t.Helper()
	var rd io.Reader
	if s, ok := body.(string); ok {
		rd = strings.NewReader(s)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if h.token != "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Error.Code
}

const base = "/v1/accounts/" + active

// ----------------------------------------------------------------- tests ---

func TestAuthenticationAndOwnership(t *testing.T) {
	h := newHarness(t)

	h.token = ""
	if rec := h.do("GET", base+"/sites", nil); rec.Code != 401 {
		t.Fatalf("no token: %d", rec.Code)
	}

	h.token = token(t, "22222222-2222-2222-2222-222222222222")
	if rec := h.do("GET", base+"/sites", nil); rec.Code != 404 || errCode(t, rec) != "account_not_found" {
		t.Fatalf("someone else's account: %d %s", rec.Code, rec.Body)
	}
	if len(h.isp.calls) != 0 {
		t.Fatal("ISPmanager was called for a foreign account")
	}
}

func TestEverythingRunsAsTheAccountsPanelUser(t *testing.T) {
	h := newHarness(t)
	h.isp.rows["webdomain"] = []ispmgr.Row{{"name": "site.uz", "active": "on", "php_version": "8.3.37", "ssl_not_used": ""}}

	rec := h.do("GET", base+"/sites", nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if c := h.isp.last("webdomain"); c == nil || c.user != "uxs1a2b3c" {
		t.Fatalf("ran as %+v", c)
	}
	var out struct{ Items []Site }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].SSL || !out.Items[0].Active {
		t.Fatalf("items = %+v", out.Items)
	}

	if rec := h.do("GET", base+"/files?path=/www", nil); rec.Code != 200 || h.files.user != "uxs1a2b3c" {
		t.Fatalf("files ran as %q: %d", h.files.user, rec.Code)
	}
}

func TestSuspendedAccountsAreReadOnly(t *testing.T) {
	h := newHarness(t)
	sus := "/v1/accounts/" + suspended
	if rec := h.do("GET", sus+"/sites", nil); rec.Code != 200 {
		t.Fatalf("read: %d", rec.Code)
	}
	for _, req := range []struct{ method, path string }{
		{"POST", sus + "/sites"}, {"POST", sus + "/databases"}, {"POST", sus + "/files/mkdir"},
		{"DELETE", sus + "/ftp/ftp1"}, {"POST", sus + "/cron"},
	} {
		if rec := h.do(req.method, req.path, map[string]string{}); rec.Code != 409 || errCode(t, rec) != "account_suspended" {
			t.Errorf("%s %s: %d %s", req.method, req.path, rec.Code, rec.Body)
		}
	}
}

func TestSiteUpdateSendsOnlyChangedFields(t *testing.T) {
	h := newHarness(t)
	h.isp.docs["webdomain.edit"] = `{"name":{"$":"site.uz"},"secure":{"$":"off"},"php_lsapi_version":{"$":"8.2"},
		"slist":[{"$name":"php_lsapi_version","val":[{"$key":"8.2","$":"8.2"},{"$key":"8.3","$":"8.3"}]}]}`

	if rec := h.do("PATCH", base+"/sites/site.uz", map[string]any{"php_version": "5.2"}); rec.Code != 400 {
		t.Fatalf("unavailable version: %d", rec.Code)
	}
	if rec := h.do("PATCH", base+"/sites/site.uz", map[string]any{"hsts": true}); rec.Code != 409 || errCode(t, rec) != "ssl_required" {
		t.Fatalf("hsts without ssl: %d %s", rec.Code, rec.Body)
	}

	rec := h.do("PATCH", base+"/sites/site.uz", map[string]any{"php_version": "8.3", "gzip": true})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var sent url.Values
	for _, c := range h.isp.calls {
		if c.fn == "webdomain.edit" && c.params.Has("php_lsapi_version") {
			sent = c.params
		}
	}
	if sent.Get("elid") != "site.uz" || sent.Get("php_lsapi_version") != "8.3" || sent.Get("srv_gzip") != "on" || len(sent) != 3 {
		t.Fatalf("sent = %v", sent)
	}
	if len(h.audit.events) == 0 || h.audit.events[len(h.audit.events)-1].Action != "site.update" {
		t.Fatalf("audit = %+v", h.audit.events)
	}
}

func TestDatabaseCreate(t *testing.T) {
	h := newHarness(t)

	rec := h.do("POST", base+"/databases", map[string]string{"name": "shop", "password": "weak"})
	if rec.Code != 400 || h.isp.last("db.edit") != nil {
		t.Fatalf("weak password reached ISPmanager: %d", rec.Code)
	}

	rec = h.do("POST", base+"/databases", map[string]string{"name": "shop", "password": "Str0ngPassw0rd"})
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	c := h.isp.last("db.edit")
	if c.params.Get("name") != "uxs1a2b3c_shop" || c.params.Get("username") != "uxs1a2b3c_shop" ||
		c.params.Get("confirm") != "Str0ngPassw0rd" || c.params.Get("server") != "MySQL" {
		t.Fatalf("sent %v", c.params)
	}
	if strings.Contains(rec.Body.String(), "Str0ngPassw0rd") {
		t.Fatal("password echoed back")
	}
}

func TestISPErrorsBecomeAPIErrors(t *testing.T) {
	h := newHarness(t)
	h.isp.fail["db.edit"] = &ispmgr.Error{Type: "exists", Message: "Database already exists"}
	if rec := h.do("POST", base+"/databases", map[string]string{"name": "shop", "password": "Str0ngPassw0rd"}); rec.Code != 409 || errCode(t, rec) != "exists" {
		t.Fatalf("exists: %d %s", rec.Code, rec.Body)
	}
	ev := h.audit.events[len(h.audit.events)-1]
	if ev.OK || ev.ErrorCode != "exists" || ev.Action != "db.create" {
		t.Fatalf("failed action audited as %+v", ev)
	}

	h.isp.fail["ftp.user.edit"] = &ispmgr.Error{Type: "value", Object: "home", Message: "bad home"}
	rec := h.do("POST", base+"/ftp", map[string]string{"name": "deploy", "password": "Str0ngPassw0rd"})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"home"`) {
		t.Fatalf("value: %d %s", rec.Code, rec.Body)
	}

	h.isp.fail["webdomain"] = ispmgr.ErrUnavailable
	if rec := h.do("GET", base+"/sites", nil); rec.Code != 502 || errCode(t, rec) != "panel_unavailable" {
		t.Fatalf("unavailable: %d %s", rec.Code, rec.Body)
	}
}

func TestCron(t *testing.T) {
	h := newHarness(t)
	bad := []map[string]string{
		{"command": "php run.php\nrm -rf ~", "schedule": "* * * * *"},
		{"command": "php run.php", "schedule": "* * *"},
		{"command": "php run.php", "schedule": "* * * * mon;id"},
	}
	for _, in := range bad {
		if rec := h.do("POST", base+"/cron", in); rec.Code != 400 {
			t.Errorf("%v accepted: %d", in, rec.Code)
		}
	}
	if h.isp.last("scheduler.edit") != nil {
		t.Fatal("invalid job reached ISPmanager")
	}

	// what ISPmanager lists once the job is stored: the reply carries its id
	stored := "*/5 * * * *\tphp ~/www/site.uz/artisan schedule:run"
	h.isp.rows["scheduler"] = []ispmgr.Row{{"key": stored, "command": "php ~/www/site.uz/artisan schedule:run", "interval": "*/5 * * * *", "active": "on"}}
	rec := h.do("POST", base+"/cron", map[string]string{"command": "php ~/www/site.uz/artisan schedule:run", "schedule": "*/5 * * * *"})
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var job CronJob
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil || job.ID != cronID(stored) || !job.Active {
		t.Fatalf("created job = %+v (%v)", job, err)
	}
	c := h.isp.last("scheduler.edit")
	if c.params.Get("schedule_type") != "type_expert" || c.params.Get("input_min") != "*/5" || c.params.Get("input_dweek") != "*" {
		t.Fatalf("sent %v", c.params)
	}

	key := "*/5 * * * *\tphp x"
	h.isp.rows["scheduler"] = []ispmgr.Row{{"key": key, "command": "php x", "interval": "*/5 * * * *", "active": "on"}}
	rec = h.do("PATCH", base+"/cron/"+cronID(key), map[string]bool{"active": false})
	if rec.Code != 200 || h.isp.last("scheduler.suspend").params.Get("elid") != key {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", base+"/cron/"+cronID("not a job"), nil); rec.Code != 404 {
		t.Fatalf("unknown job: %d", rec.Code)
	}
}

func TestMailboxAndUsage(t *testing.T) {
	h := newHarness(t)
	if rec := h.do("POST", base+"/mail/boxes", map[string]any{"address": "info@@site.uz", "password": "Str0ngPassw0rd"}); rec.Code != 400 {
		t.Fatalf("bad address: %d", rec.Code)
	}
	rec := h.do("POST", base+"/mail/boxes", map[string]any{"address": "Info@Site.uz", "password": "Str0ngPassw0rd", "quota_mb": 500})
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	c := h.isp.last("email.edit")
	if c.params.Get("name") != "info" || c.params.Get("domainname") != "site.uz" || c.params.Get("maxsize") != "500" {
		t.Fatalf("sent %v", c.params)
	}

	h.isp.rows["userstat"] = []ispmgr.Row{
		{"name": "Disk", "name#orig": "limit_quota", "units#orig": "mib", "usages_used": "120", "usages_total": "10240"},
		{"name": "junk"},
	}
	rec = h.do("GET", base+"/usage", nil)
	var out struct{ Items []Usage }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].Key != "limit_quota" || out.Items[0].Total != 10240 {
		t.Fatalf("usage = %+v", out.Items)
	}
}

func TestEditorSaveAndBodyLimit(t *testing.T) {
	h := newHarness(t)
	rec := h.do("PUT", base+"/files/content", map[string]any{"path": "/www/site.uz/.htaccess", "content": "RewriteEngine On\n"})
	if rec.Code != 200 || h.files.written != "RewriteEngine On\n" {
		t.Fatalf("%d %s %q", rec.Code, rec.Body, h.files.written)
	}
	huge := `{"path":"/a","content":"` + strings.Repeat("x", maxJSONBody) + `"}`
	if rec := h.do("PUT", base+"/files/content", huge); rec.Code != 413 {
		t.Fatalf("huge body: %d", rec.Code)
	}
}

func TestValidators(t *testing.T) {
	for in, want := range map[string]string{"Site.UZ.": "site.uz", "xn--80ak6aa92e.com": "xn--80ak6aa92e.com", "a.b.example": "a.b.example"} {
		if got, ok := domain(in); !ok || got != want {
			t.Errorf("domain(%q) = %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"localhost", "-a.uz", "a..uz", "a.uz/../x", "a_b.uz", "a.1"} {
		if _, ok := domain(bad); ok {
			t.Errorf("domain(%q) accepted", bad)
		}
	}
	if _, ok := strongPassword("Abcdefghi1"); !ok {
		t.Error("good password refused")
	}
	for _, bad := range []string{"short1A", "alllowercase1", "NoDigitsHere", "Has space 1A", "Кириллица1A"} {
		if _, ok := strongPassword(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

type fakeDBAdmin struct {
	user, pair, db string
	err            error
}

func (f *fakeDBAdmin) Open(_ context.Context, user, pair, db string) (*dbadmin.Session, error) {
	f.user, f.pair, f.db = user, pair, db
	if f.err != nil {
		return nil, f.err
	}
	return &dbadmin.Session{
		Cookies: []*http.Cookie{{Name: "pmaAuth-1_https", Value: "a", Path: "/dbadmin/", Secure: true, HttpOnly: true}},
		URL:     "https://m.example/dbadmin/index.php?route=/database/structure&db=" + db,
	}, nil
}

func TestPhpMyAdminOneTimeLink(t *testing.T) {
	h := newHarness(t)
	pma := &fakeDBAdmin{}
	s := New(Deps{
		ISP: h.isp, Accounts: fakeAccounts{}, Files: h.files, Audit: h.audit, DBAdmin: pma,
		Verifier: auth.NewVerifier(secret, "xosting-auth", "xosting-api"),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	h.h = s.Handler()
	h.isp.rows["db"] = []ispmgr.Row{{"name": "uxs1a2b3c_shop", "pair": "uxs1a2b3c_shop->MySQL"}}

	if rec := h.do("POST", base+"/databases/uxs1a2b3c_other/phpmyadmin", nil); rec.Code != 404 {
		t.Fatalf("unknown database: %d", rec.Code)
	}
	if rec := h.do("POST", "/v1/accounts/"+suspended+"/databases/uxs1a2b3c_shop/phpmyadmin", nil); rec.Code != 409 {
		t.Fatalf("suspended account: %d", rec.Code)
	}
	rec := h.do("POST", base+"/databases/uxs1a2b3c_shop/phpmyadmin", nil)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !strings.HasPrefix(out.URL, "/api/panel/v1/dbadmin/") || len(out.URL) < 60 {
		t.Fatalf("link %q", out.URL)
	}
	path := strings.TrimPrefix(out.URL, "/api/panel")

	h.token = "" // the browser opens it as a plain navigation
	open := h.do("GET", path, nil)
	if open.Code != http.StatusSeeOther || !strings.Contains(open.Header().Get("Location"), "db=uxs1a2b3c_shop") {
		t.Fatalf("open: %d %v", open.Code, open.Header())
	}
	if pma.user != "uxs1a2b3c" || pma.pair != "uxs1a2b3c_shop->MySQL" {
		t.Fatalf("opened as %q %q", pma.user, pma.pair)
	}
	if c := open.Header().Get("Set-Cookie"); !strings.Contains(c, "pmaAuth-1_https=a") || !strings.Contains(c, "Path=/dbadmin/") || !strings.Contains(c, "Secure") {
		t.Fatalf("cookie %q", c)
	}

	again := h.do("GET", path, nil) // single use
	if again.Code != http.StatusSeeOther || again.Header().Get("Location") != "/?dbadmin=expired" || again.Header().Get("Set-Cookie") != "" {
		t.Fatalf("reused: %d %v", again.Code, again.Header())
	}
	if h.do("GET", "/v1/dbadmin/made-up", nil).Header().Get("Set-Cookie") != "" {
		t.Fatal("a made-up ticket signed in")
	}

	h.token = token(t, me)
	pma.err = errors.New("phpMyAdmin said no")
	rec = h.do("POST", base+"/databases/uxs1a2b3c_shop/phpmyadmin", nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	h.token = ""
	failed := h.do("GET", strings.TrimPrefix(out.URL, "/api/panel"), nil)
	if loc := failed.Header().Get("Location"); loc != "/a/"+active+"/databases?dbadmin=failed" {
		t.Fatalf("failure goes to %q", loc)
	}
}

func TestTicketsExpire(t *testing.T) {
	ts := newTickets()
	now := time.Now()
	ts.now = func() time.Time { return now }
	id := ts.issue(ticket{user: "u"})
	now = now.Add(ticketTTL + time.Second)
	if _, ok := ts.take(id); ok {
		t.Fatal("an expired ticket was accepted")
	}
}

func TestNewSiteDefaultsToPHP74(t *testing.T) {
	h := newHarness(t)
	h.isp.docs["webdomain.edit"] = `{"php_lsapi_version":{"$":"8.4"},
		"slist":[{"$name":"php_lsapi_version","val":[{"$key":"7.4","$":"7.4"},{"$key":"8.4","$":"8.4"}]}]}`
	created := func() string {
		for i := len(h.isp.calls) - 1; i >= 0; i-- {
			if c := h.isp.calls[i]; c.fn == "webdomain.edit" && c.params.Get("name") != "" {
				return c.params.Get("php_lsapi_version")
			}
		}
		return ""
	}
	if rec := h.do("POST", base+"/sites", map[string]string{"name": "new.uz"}); rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if v := created(); v != "7.4" {
		t.Fatalf("default PHP %q", v)
	}
	if rec := h.do("POST", base+"/sites", map[string]string{"name": "other.uz", "php_version": "8.4"}); rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if v := created(); v != "8.4" {
		t.Fatalf("chosen PHP %q", v)
	}
}
