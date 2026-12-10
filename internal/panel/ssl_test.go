package panel

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
)

type fakeDNS map[string][]string

func (d fakeDNS) LookupHost(_ context.Context, host string) ([]string, error) {
	if a, ok := d[host]; ok {
		return a, nil
	}
	return nil, errors.New("no such host")
}

func sslHarness(t *testing.T, dns fakeDNS) *harness {
	h := newHarness(t)
	s := New(Deps{
		ISP: h.isp, Accounts: fakeAccounts{}, Files: h.files, Audit: h.audit, DNS: dns, SSLPoll: time.Millisecond,
		Verifier: auth.NewVerifier(secret, "xosting-auth", "xosting-api"),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	h.h = s.Handler()
	h.isp.rows["webdomain"] = []ispmgr.Row{{"name": "shop.uz"}}
	h.isp.docs["webdomain.edit"] = `{"name":{"$":"shop.uz"},"aliases":{"$":"www.shop.uz"},"secure":{"$":"on"},
		"ssl_cert":{"$":"shop.uz_le1"},"redirect_http":{"$":"on"},"ipaddrs":{"$":"203.0.113.10"}}`
	h.isp.docs["letsencrypt.generate"] = `{"crtname":{"$":"shop.uz_le2"}}`
	return h
}

func (h *harness) calls(fn string) []call {
	h.isp.mu.Lock()
	defer h.isp.mu.Unlock()
	var out []call
	for _, c := range h.isp.calls {
		if c.fn == fn {
			out = append(out, c)
		}
	}
	return out
}

func TestSSLOverview(t *testing.T) {
	h := sslHarness(t, nil)
	soon := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	h.isp.rows["sslcert"] = []ispmgr.Row{
		{"key": "shop.uz_le1", "info": "shop.uz www.shop.uz", "type": "ssl_existing", "is_letsencrypt": "on", "valid_after": "2099-03-01", "webdomains": "shop.uz"},
		{"key": "shop.uz_le2", "info": "shop.uz", "type": "ssl_selfsigned", "is_letsencrypt": "on", "letsencrypt_verifying": "on", "letsencrypt_has_error": "on", "valid_after": "2099-12-01"},
		{"key": "old", "info": "shop.uz", "type": "ssl_selfsigned", "is_letsencrypt": "on", "letsencrypt_failed": "on"},
		{"key": "mine", "info": "shop.uz", "type": "ssl_existing", "valid_after": soon},
		{"key": "shop.uz", "info": "shop.uz", "type": "ssl_selfsigned", "valid_after": "2099-01-01"},
	}
	rec := h.do("GET", base+"/ssl", nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		Certificates []Certificate
		Sites        []SiteSSL
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	got := map[string]string{}
	for _, c := range out.Certificates {
		got[c.Name] = c.Kind + "/" + c.State
	}
	want := map[string]string{"shop.uz_le1": "letsencrypt/valid", "shop.uz_le2": "letsencrypt/pending", "old": "letsencrypt/failed", "mine": "custom/expiring", "shop.uz": "selfsigned/valid"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s, want %s", k, got[k], v)
		}
	}
	if out.Certificates[0].Name != "shop.uz_le1" {
		t.Errorf("the certificate in use is not first: %v", out.Certificates[0].Name)
	}
	st := out.Sites[0]
	if st.Name != "shop.uz" || st.State != "valid" || !st.RedirectHTTP || len(st.Names) != 2 {
		t.Errorf("site %+v", st)
	}
	if strings.Contains(rec.Body.String(), "PRIVATE") {
		t.Fatal("a key in the answer")
	}
}

func TestLetsEncryptOrder(t *testing.T) {
	h := sslHarness(t, fakeDNS{"shop.uz": {"203.0.113.10"}, "www.shop.uz": {"198.51.100.1"}})

	// www does not point here: refused before Let's Encrypt is asked
	rec := h.do("POST", base+"/ssl/letsencrypt", map[string]any{"site": "shop.uz"})
	if rec.Code != 409 || errCode(t, rec) != "dns_not_pointing" || !strings.Contains(rec.Body.String(), "www.shop.uz") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(h.calls("letsencrypt.generate")) != 0 {
		t.Fatal("ordered anyway")
	}
	if rec := h.do("POST", base+"/ssl/letsencrypt", map[string]any{"site": "shop.uz", "names": []string{"evil.com"}}); rec.Code != 400 {
		t.Fatalf("foreign name: %d", rec.Code)
	}

	// the main name alone
	rec = h.do("POST", base+"/ssl/letsencrypt", map[string]any{"site": "shop.uz", "names": []string{"shop.uz"}})
	if rec.Code != 202 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var order call
	for _, c := range h.calls("letsencrypt.generate") {
		if c.params.Get("domain") != "" {
			order = c
		}
	}
	if order.params.Get("domain") != "shop.uz" || order.params.Get("wildcard") != "off" || order.params.Get("crtname") != "shop.uz_le2" || order.user != "uxs1a2b3c" {
		t.Fatalf("order %v", order.params)
	}
}

func TestLetsEncryptNotOrderedTwice(t *testing.T) {
	h := sslHarness(t, fakeDNS{"shop.uz": {"203.0.113.10"}, "www.shop.uz": {"203.0.113.10"}})
	h.isp.rows["sslcert"] = []ispmgr.Row{{"key": "shop.uz_le2", "info": "shop.uz www.shop.uz", "is_letsencrypt": "on", "letsencrypt_processing": "on"}}
	if rec := h.do("POST", base+"/ssl/letsencrypt", map[string]any{"site": "shop.uz"}); rec.Code != 409 || errCode(t, rec) != "ssl_pending" {
		t.Fatalf("while pending: %d %s", rec.Code, rec.Body)
	}

	// issued already (by an earlier order): reused, not ordered
	h.isp.rows["sslcert"] = []ispmgr.Row{{"key": "shop.uz_le1", "info": "shop.uz www.shop.uz", "type": "ssl_existing", "is_letsencrypt": "on", "valid_after": "2099-01-01"}}
	rec := h.do("POST", base+"/ssl/letsencrypt", map[string]any{"site": "shop.uz"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "installed") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, c := range h.calls("letsencrypt.generate") {
		if c.params.Get("domain") != "" {
			t.Fatal("ordered although a valid certificate covers the names")
		}
	}
	last := h.calls("webdomain.edit")
	p := last[len(last)-1].params
	if p.Get("ssl_cert") != "shop.uz_le1" || p.Get("redirect_http") != "on" || p.Get("elid") != "shop.uz" {
		t.Fatalf("assigned %v", p)
	}
}

func TestAssignAndDelete(t *testing.T) {
	h := sslHarness(t, nil)
	h.isp.rows["sslcert"] = []ispmgr.Row{
		{"key": "shop.uz_le1", "info": "shop.uz www.shop.uz", "type": "ssl_existing", "is_letsencrypt": "on", "valid_after": "2099-01-01", "webdomains": "shop.uz"},
		{"key": "other", "info": "other.uz", "type": "ssl_existing", "valid_after": "2099-01-01"},
		{"key": "gone", "info": "shop.uz", "type": "ssl_existing", "valid_after": "2020-01-01"},
	}
	if rec := h.do("POST", base+"/ssl/certificates/other/assign", map[string]any{"site": "shop.uz"}); errCode(t, rec) != "ssl_names_mismatch" {
		t.Fatalf("wrong names: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", base+"/ssl/certificates/gone/assign", map[string]any{"site": "shop.uz"}); errCode(t, rec) != "ssl_expired" {
		t.Fatalf("expired: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", base+"/ssl/certificates/nope/assign", map[string]any{"site": "shop.uz"}); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
	if rec := h.do("POST", base+"/ssl/certificates/shop.uz_le1/assign", map[string]any{"site": "shop.uz", "redirect_http": true}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	if rec := h.do("DELETE", base+"/ssl/certificates/shop.uz_le1", nil); errCode(t, rec) != "cert_in_use" {
		t.Fatalf("in use: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", base+"/ssl/certificates/other", nil); rec.Code != 204 || h.isp.last("sslcert.delete").params.Get("elid") != "other" {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := h.do("DELETE", "/v1/accounts/"+suspended+"/ssl/certificates/other", nil); rec.Code != 409 {
		t.Fatalf("suspended: %d", rec.Code)
	}
}

func selfSigned(t *testing.T, names []string, notAfter time.Time) (crt, key string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalPKCS8PrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
}

func TestUploadOwnCertificate(t *testing.T) {
	h := sslHarness(t, nil)
	crt, key := selfSigned(t, []string{"shop.uz", "www.shop.uz"}, time.Now().AddDate(1, 0, 0))
	_, otherKey := selfSigned(t, []string{"shop.uz"}, time.Now().AddDate(1, 0, 0))
	old, oldKey := selfSigned(t, []string{"shop.uz"}, time.Now().Add(-time.Minute))
	alien, alienKey := selfSigned(t, []string{"other.uz"}, time.Now().AddDate(1, 0, 0))

	cases := []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"certificate": "junk", "key": key}, "certificate"},
		{map[string]any{"certificate": crt, "key": otherKey}, "key"},
		{map[string]any{"certificate": old, "key": oldKey}, "certificate"},
		{map[string]any{"certificate": crt, "key": key, "chain": key}, "chain"},
		{map[string]any{"certificate": alien, "key": alienKey, "site": "shop.uz"}, "site"},
		{map[string]any{"certificate": crt, "key": key, "name": "../x"}, "name"},
	}
	for _, c := range cases {
		rec := h.do("POST", base+"/ssl/certificates", c.body)
		var e struct {
			Error struct{ Details map[string]any }
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != 400 || e.Error.Details[c.field] == nil {
			t.Errorf("%s: %d %s", c.field, rec.Code, rec.Body)
		}
	}
	if h.isp.last("sslcert.setcrt") != nil {
		t.Fatal("an invalid certificate reached ISPmanager")
	}

	rec := h.do("POST", base+"/ssl/certificates", map[string]any{"certificate": crt, "key": key, "site": "shop.uz", "redirect_http": true})
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"name":"shop.uz_own"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "PRIVATE") {
		t.Fatal("the key was echoed")
	}
	set := h.isp.last("sslcert.setcrt").params
	if set.Get("crtname") != "shop.uz_own" || !strings.Contains(set.Get("key"), "PRIVATE KEY") {
		t.Fatalf("setcrt %v", set.Get("crtname"))
	}
	edits := h.calls("webdomain.edit")
	if p := edits[len(edits)-1].params; p.Get("ssl_cert") != "shop.uz_own" || p.Get("redirect_http") != "on" {
		t.Fatalf("not put on the site: %v", p)
	}
}
