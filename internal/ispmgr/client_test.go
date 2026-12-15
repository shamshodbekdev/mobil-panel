package ispmgr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func server(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(Options{BaseURL: srv.URL, Username: "root", Password: "s3cret", MaxConcurrent: 2})
}

func TestCallSendsCredentialsInTheBodyAndActsAsTheUser(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/ispmgr" || r.URL.RawQuery != "" {
			t.Errorf("credentials must not be in the URL: %s %s", r.Method, r.URL)
		}
		_ = r.ParseForm()
		if r.PostForm.Get("authinfo") != "root:s3cret" || r.PostForm.Get("su") != "uxs1" ||
			r.PostForm.Get("func") != "webdomain" || r.PostForm.Get("out") != "json" {
			t.Errorf("form = %v", r.PostForm)
		}
		io.WriteString(w, `{"doc":{"elem":[
			{"name":{"$":"site.uz"},"active":{"$":"on"},"id":"7"},
			{"name":"blog.uz","active":{"$":"off"},"size":12,"database":{"$orig":"db_not_assigned","$":"Not used"}}
		]}}`)
	})

	rows, err := c.List(context.Background(), "webdomain", "uxs1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["name"] != "site.uz" || !rows[0].On("active") || rows[0].Int("id") != 7 ||
		rows[1]["name"] != "blog.uz" || rows[1].On("active") || rows[1].Int("size") != 12 ||
		rows[1]["database"] != "Not used" || rows[1]["database"+OrigSuffix] != "db_not_assigned" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestSingleElementIsAList(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"doc":{"elem":{"name":{"$":"only"}}}}`)
	})
	rows, err := c.List(context.Background(), "db", "uxs1", nil)
	if err != nil || len(rows) != 1 || rows[0]["name"] != "only" {
		t.Fatalf("rows = %+v err = %v", rows, err)
	}
}

func TestErrorsAreTyped(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"doc":{"error":{"$type":"exists","$object":"db","msg":{"$":"Database already exists "}}}}`)
	})
	err := c.Do(context.Background(), "db.edit", "uxs1", url.Values{"name": {"x"}})
	var e *Error
	if !errors.As(err, &e) || e.Type != "exists" || e.Message != "Database already exists" || !IsType(err, "exists") {
		t.Fatalf("err = %#v", err)
	}
}

func TestServerFailuresAreUnavailable(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) })
	if _, err := c.Call(context.Background(), "user", "", nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	c = server(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html>") })
	if _, err := c.Call(context.Background(), "user", "", nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidUserIsRefusedBeforeAnyRequest(t *testing.T) {
	var hits int32
	c := server(t, func(http.ResponseWriter, *http.Request) { atomic.AddInt32(&hits, 1) })
	for _, u := range []string{"root&func=user.delete", "../x", "A", strings.Repeat("a", 40)} {
		if _, err := c.Call(context.Background(), "file", u, nil); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
	if hits != 0 {
		t.Fatalf("%d requests sent", hits)
	}
}

func TestConcurrencyIsCapped(t *testing.T) {
	var inFlight, peak int32
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		n := atomic.AddInt32(&inFlight, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		io.WriteString(w, `{"doc":{}}`)
	})
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() { _, _ = c.Call(context.Background(), "user", "", nil); done <- struct{}{} }()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	if peak > 2 {
		t.Fatalf("peak concurrency %d > 2", peak)
	}
}

func TestDownloadStreamsBinaryAndReportsRefusals(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("out") != "" {
			t.Errorf("download must not ask for JSON")
		}
		if r.PostForm.Get("elid") == "missing.zip" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"doc":{"error":{"$type":"missed","msg":{"$":"No such file"}}}}`)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="site.zip"`)
		io.WriteString(w, "PK\x03\x04data")
	})

	s, err := c.Download(context.Background(), "file.download", "uxs1", url.Values{"elid": {"site.zip"}})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(s.Body)
	s.Body.Close()
	if s.FileName != "site.zip" || s.ContentType != "application/zip" || string(body) != "PK\x03\x04data" {
		t.Fatalf("stream = %+v %q", s, body)
	}

	if _, err := c.Download(context.Background(), "file.download", "uxs1", url.Values{"elid": {"missing.zip"}}); !IsType(err, "missed") {
		t.Fatalf("err = %v", err)
	}

	// both downloads released their slot
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		if err := c.acquire(ctx); err != nil {
			t.Fatalf("slot leaked: %v", err)
		}
	}
}

func TestOptions(t *testing.T) {
	var d Doc
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"doc":{"slist":[
			{"$name":"php_version","val":[{"$key":"8.3","$":"8.3.37 (alt)"},{"$key":"8.4","$":"8.4.28 (alt)"}]},
			{"$name":"other","val":{"$key":"x","$":"X"}}
		]}}`)
	})
	d, err := c.Call(context.Background(), "webdomain.edit", "uxs1", nil)
	if err != nil {
		t.Fatal(err)
	}
	opts := d.Options("php_version")
	if len(opts) != 2 || opts[1].Key != "8.4" || opts[1].Label != "8.4.28 (alt)" {
		t.Fatalf("options = %+v", opts)
	}
	if o := d.Options("other"); len(o) != 1 || o[0].Key != "x" {
		t.Fatalf("single option = %+v", o)
	}
}

func TestValuesKeepsOnlyScalarFields(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"doc":{"$func":"webdomain.edit","name":{"$":"site.uz"},"hsts":{"$":"on"},
			"dirindex":{},"aliases":"www.site.uz","messages":{"msg":{"x":"y"}},
			"slist":[{"$name":"php","val":[]}],"tips":{"tip":"t"}}}`)
	})
	d, err := c.Call(context.Background(), "webdomain.edit", "uxs1", nil)
	if err != nil {
		t.Fatal(err)
	}
	v := d.Values()
	if v.Get("name") != "site.uz" || v.Get("hsts") != "on" || v.Get("aliases") != "www.site.uz" || !v.Has("dirindex") {
		t.Fatalf("values = %v", v)
	}
	for _, k := range []string{"$func", "messages", "slist", "tips"} {
		if v.Has(k) {
			t.Errorf("%s leaked into the form", k)
		}
	}
}

func TestUserSessionIsTheAdministratorsSu(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		// su as the administrator: no su= field, the user goes in elid
		if r.PostForm.Get("func") != "su" || r.PostForm.Get("elid") != "uxs1" || r.PostForm.Get("su") != "" {
			t.Errorf("form = %v", r.PostForm)
		}
		io.WriteString(w, `{"doc":{"auth":{"$id":"abc123","$level":"16"}}}`)
	})
	sid, err := c.UserSession(context.Background(), "uxs1")
	if err != nil || sid != "abc123" {
		t.Fatalf("sid = %q err = %v", sid, err)
	}
	if _, err := c.UserSession(context.Background(), "../root"); err == nil {
		t.Error("an invalid user name was accepted")
	}
}
