package dbadmin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

const (
	user = "uxs1a2b3c"
	pair = "uxs1a2b3c_shop->MySQL"
	pass = `p&ss'"<word>`
)

type fakeAdmin struct {
	mu   sync.Mutex
	keys map[string]string // key -> user
	err  error
}

func (a *fakeAdmin) Do(_ context.Context, fn, su string, p url.Values) error {
	if a.err != nil {
		return a.err
	}
	if fn != "session.newkey" || su != "" {
		return fmt.Errorf("unexpected %s as %q", fn, su)
	}
	a.mu.Lock()
	a.keys[p.Get("key")] = p.Get("username")
	a.mu.Unlock()
	return nil
}

type world struct {
	admin     *fakeAdmin
	isp, pma  *httptest.Server
	loggedOut bool
	posted    url.Values
	badPass   bool
}

func newWorld(t *testing.T) *world {
	w := &world{admin: &fakeAdmin{keys: map[string]string{}}}
	w.isp = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/ispmgr" && q.Get("func") == "auth":
			w.admin.mu.Lock()
			who, ok := w.admin.keys[q.Get("key")]
			delete(w.admin.keys, q.Get("key")) // single use
			w.admin.mu.Unlock()
			if !ok || who != q.Get("username") {
				io.WriteString(rw, `{"doc":{"error":{"$type":"auth"}}}`)
				return
			}
			io.WriteString(rw, `{"doc":{"auth":{"$id":"sess-1","$level":"16"}}}`)
		case r.URL.Path == "/ispmgr" && q.Get("func") == "logon":
			w.loggedOut = q.Get("auth") == "sess-1"
		case r.URL.Path == "/mancgi/dbadmin":
			if q.Get("auth") != "sess-1" || q.Get("elid") != pair {
				io.WriteString(rw, "Type: 'value' Object: 'auth' Value: ''")
				return
			}
			fmt.Fprintf(rw, `<body onload='document.forms.myadmin.submit()'><form method='post' name='myadmin' action='http://isp.example/x/phpmyadmin/'>`+
				`<input type='text' name='pma_username' value='uxs1a2b3c_shop'/><input type='password' name='pma_password' value='%s'/>`+
				`<input type='hidden' name='server' value='1'/><input type='submit' name='loginSubmit' value='Login' /></form></body>`,
				strings.NewReplacer("&", "&amp;", "'", "&#39;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(pass))
		default:
			http.NotFound(rw, r)
		}
	}))
	w.pma = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dbadmin/index.php" {
			http.NotFound(rw, r)
			return
		}
		if r.Method == http.MethodGet {
			http.SetCookie(rw, &http.Cookie{Name: "phpMyAdmin_https", Value: "s1", Path: "/dbadmin/", Secure: true, HttpOnly: true})
			io.WriteString(rw, `<form><input type="hidden" name="set_session" value="s1"><input type="hidden" name="token" value="tok-1"><input name="pma_username"></form>`)
			return
		}
		_ = r.ParseForm()
		w.posted = r.PostForm
		c, err := r.Cookie("phpMyAdmin_https")
		if err != nil || c.Value != "s1" || r.PostForm.Get("token") != "tok-1" || r.PostForm.Get("pma_password") != pass || w.badPass {
			io.WriteString(rw, `<input name="pma_username">`) // the login form again
			return
		}
		http.SetCookie(rw, &http.Cookie{Name: "pmaUser-1_https", Value: "u", Path: "/dbadmin/", Secure: true, HttpOnly: true})
		http.SetCookie(rw, &http.Cookie{Name: "pmaAuth-1_https", Value: "a", Path: "/dbadmin/", Domain: "pma.internal", Secure: true, HttpOnly: true})
		http.Redirect(rw, r, "/dbadmin/index.php?route=/", http.StatusFound)
	}))
	t.Cleanup(w.isp.Close)
	t.Cleanup(w.pma.Close)
	return w
}

func (w *world) opener(t *testing.T) *Opener {
	// both fake servers use httptest's certificate; trust it for both
	o, err := New(Options{ISPURL: w.isp.URL, PMAURL: w.pma.URL + "/dbadmin/", Admin: w.admin, Transport: w.pma.Client().Transport})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestOpenSignsInWithoutThePasswordLeavingTheServer(t *testing.T) {
	w := newWorld(t)
	s, err := w.opener(t).Open(context.Background(), user, pair, "uxs1a2b3c_shop")
	if err != nil {
		t.Fatal(err)
	}
	if !w.loggedOut {
		t.Error("the ISPmanager session was left open")
	}
	if w.posted.Get("pma_username") != "uxs1a2b3c_shop" || w.posted.Get("server") != "1" || w.posted.Get("set_session") != "s1" {
		t.Errorf("posted %v", w.posted)
	}
	names := map[string]*http.Cookie{}
	for _, c := range s.Cookies {
		names[c.Name] = c
	}
	auth := names["pmaAuth-1_https"]
	if auth == nil || names["phpMyAdmin_https"] == nil || names["pmaUser-1_https"] == nil {
		t.Fatalf("cookies %v", s.Cookies)
	}
	if auth.Domain != "" || auth.Path != "/dbadmin/" || !auth.Secure || !auth.HttpOnly {
		t.Errorf("auth cookie attributes %+v", auth)
	}
	for _, c := range s.Cookies {
		if strings.Contains(c.Value, "ss'") {
			t.Fatal("the password ended up in a cookie")
		}
	}
	u, _ := url.Parse(s.URL)
	if u.Path != "/dbadmin/index.php" || u.Query().Get("db") != "uxs1a2b3c_shop" || u.Query().Get("route") != "/database/structure" {
		t.Errorf("url %s", s.URL)
	}
}

func TestOpenFailures(t *testing.T) {
	w := newWorld(t)
	o := w.opener(t)

	if _, err := o.Open(context.Background(), user, "uxs1a2b3c_other->MySQL", "uxs1a2b3c_other"); err == nil {
		t.Error("a database ISPmanager gave no sign-in for was opened")
	}
	if !w.loggedOut {
		t.Error("the ISPmanager session was left open after a failure")
	}

	w.badPass = true
	if _, err := o.Open(context.Background(), user, pair, "uxs1a2b3c_shop"); !errors.Is(err, ErrFailed) {
		t.Errorf("rejected sign-in: %v", err)
	}

	w.admin.err = errors.New("ispmanager down")
	if _, err := o.Open(context.Background(), user, pair, "uxs1a2b3c_shop"); err == nil {
		t.Error("no error without a session key")
	}
}

func TestNewValidates(t *testing.T) {
	for _, pma := range []string{"http://m.example/dbadmin/", "https://m.example/dbadmin", "::"} {
		if _, err := New(Options{ISPURL: "https://isp.example:1500", PMAURL: pma}); err == nil {
			t.Errorf("accepted %q", pma)
		}
	}
}

func TestInputsDecodesEntitiesAndBothQuotes(t *testing.T) {
	in := inputs([]byte(`<input name='a' value='x&amp;y'><input value="2" name="b"><input name="a" value="later">`))
	if in["a"] != "x&y" || in["b"] != "2" {
		t.Fatalf("%v", in)
	}
}
