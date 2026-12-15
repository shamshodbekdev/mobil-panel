package panel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// ------------------------------------------------------------- certificates
//
// The SSL screen lists a hosting's certificates and its sites' HTTPS state,
// orders Let's Encrypt certificates, takes the customer's own certificate,
// puts a certificate on a site and deletes unused ones.
//
// Let's Encrypt issues at most five certificates for the same names a week, so
// an order is refused while one for the site is still in progress, a valid
// certificate that already covers the names is put on the site instead of
// ordering another, and names whose DNS does not point at the site's server are
// reported before anything is asked of Let's Encrypt.

// Certificate is one of a hosting's certificates. Keys never leave the server.
type Certificate struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`  // letsencrypt, custom, selfsigned
	State      string   `json:"state"` // valid, expiring, expired, pending, failed
	Names      []string `json:"names"`
	ValidUntil string   `json:"valid_until,omitempty"`
	Sites      []string `json:"sites"`
	Retrying   bool     `json:"retrying,omitempty"` // a pending order that has already failed once
}

// SiteSSL is a site's HTTPS state.
type SiteSSL struct {
	Name         string   `json:"name"`
	Names        []string `json:"names"` // the site and its aliases
	Secure       bool     `json:"secure"`
	Certificate  string   `json:"certificate"`
	State        string   `json:"state"` // as its certificate's; "none" without HTTPS
	RedirectHTTP bool     `json:"redirect_http"`
	HSTS         bool     `json:"hsts"`
}

// expiringIn is when a certificate is shown as expiring (Let's Encrypt renews at 30 days).
const expiringIn = 14 * 24 * time.Hour

func certFromRow(row ispmgr.Row, now time.Time) Certificate {
	c := Certificate{Name: row["key"], Names: strings.Fields(row["info"]), Sites: strings.Fields(row["webdomains"])}
	if c.Name == "" {
		c.Name = row["name"]
	}
	existing, selfSigned := certType(row)
	switch {
	case row.On("is_letsencrypt"):
		c.Kind = "letsencrypt"
	case existing && !selfSigned:
		c.Kind = "custom"
	default:
		c.Kind = "selfsigned"
	}
	if t, err := time.Parse("2006-01-02", row["valid_after"]); err == nil { // ISPmanager's name for the end date
		c.ValidUntil = t.Format("2006-01-02")
	}
	switch {
	case c.Kind == "letsencrypt" && (row.On("letsencrypt_processing") || row.On("letsencrypt_verifying")):
		c.State, c.Retrying = "pending", row.On("letsencrypt_has_error")
	case c.Kind == "letsencrypt" && (!existing || selfSigned):
		c.State = "failed"
	default:
		c.State = validity(c.ValidUntil, now)
	}
	if c.Sites == nil {
		c.Sites = []string{}
	}
	return c
}

// certType tells an issued certificate from ISPmanager's self-signed stand-in.
// The text output carries codes (type=ssl_existing), but the JSON list the panel
// reads shows the type as display text ("Existing ", "Self-signed") and leaves
// cert_type out for Let's Encrypt certificates: both forms are understood, or
// every issued certificate would look failed.
func certType(row ispmgr.Row) (existing, selfSigned bool) {
	for _, v := range []string{row["cert_type"], row["type"]} {
		t := strings.ToLower(strings.TrimSpace(v))
		switch {
		case t == "ssl_existing" || strings.HasPrefix(t, "exist"):
			existing = true
		case t == "ssl_selfsigned" || strings.HasPrefix(t, "self"):
			selfSigned = true
		}
	}
	return existing, selfSigned
}

func validity(until string, now time.Time) string {
	t, err := time.Parse("2006-01-02", until)
	switch {
	case err != nil:
		return "valid"
	case !now.Before(t.Add(24 * time.Hour)):
		return "expired"
	case t.Sub(now) < expiringIn:
		return "expiring"
	}
	return "valid"
}

func (s *Server) certificates(ctx context.Context, user string) ([]Certificate, error) {
	rows, err := s.ISP.List(ctx, "sslcert", user, nil)
	if err != nil {
		return nil, ispError(err)
	}
	now := time.Now().UTC()
	out := make([]Certificate, 0, len(rows))
	for _, row := range rows {
		out = append(out, certFromRow(row, now))
	}
	// in use first, then the newest end date
	sort.SliceStable(out, func(i, j int) bool {
		if (len(out[i].Sites) > 0) != (len(out[j].Sites) > 0) {
			return len(out[i].Sites) > 0
		}
		return out[i].ValidUntil > out[j].ValidUntil
	})
	return out, nil
}

func (s *Server) sslOverview(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	certs, err := s.certificates(r.Context(), a.PanelUser)
	if err != nil {
		return err
	}
	byName := map[string]Certificate{}
	for _, c := range certs {
		byName[c.Name] = c
	}
	rows, err := s.ISP.List(r.Context(), "webdomain", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	sites := make([]SiteSSL, 0, len(rows))
	for _, row := range rows {
		doc, err := s.ISP.Call(r.Context(), "webdomain.edit", a.PanelUser, url.Values{"elid": {row["name"]}})
		if err != nil {
			return ispError(err)
		}
		st := SiteSSL{
			Name:         row["name"],
			Names:        append([]string{row["name"]}, strings.Fields(strings.ReplaceAll(doc.Str("aliases"), ",", " "))...),
			Secure:       doc.Str("secure") == "on",
			RedirectHTTP: doc.Str("redirect_http") == "on",
			HSTS:         doc.Str("hsts") == "on",
			State:        "none",
		}
		if st.Secure {
			st.Certificate = doc.Str("ssl_cert")
			st.State = "selfsigned"
			if c, ok := byName[st.Certificate]; ok && c.Kind != "selfsigned" {
				st.State = c.State
				if c.State == "pending" || c.State == "failed" {
					st.State = "selfsigned" // ISPmanager serves its stand-in until issued
				}
			}
		}
		sites = append(sites, st)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"certificates": certs, "sites": sites})
	return nil
}

// siteNames returns a site's name and aliases, or not_found.
func (s *Server) siteNames(ctx context.Context, user, site string) ([]string, ispmgr.Doc, error) {
	name, ok := domain(site)
	if !ok {
		return nil, nil, httpx.NewError(http.StatusNotFound, "not_found", "Site not found.")
	}
	doc, err := s.ISP.Call(ctx, "webdomain.edit", user, url.Values{"elid": {name}})
	if err != nil {
		if ispmgr.IsType(err, "missed") || ispmgr.IsType(err, "value") {
			return nil, nil, httpx.NewError(http.StatusNotFound, "not_found", "Site not found.")
		}
		return nil, nil, ispError(err)
	}
	if doc.Str("name") != "" && doc.Str("name") != name {
		return nil, nil, httpx.NewError(http.StatusNotFound, "not_found", "Site not found.")
	}
	return append([]string{name}, strings.Fields(strings.ReplaceAll(doc.Str("aliases"), ",", " "))...), doc, nil
}

// Resolver looks names up; tests replace it.
type Resolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
}

func (s *Server) resolver() Resolver {
	if s.DNS != nil {
		return s.DNS
	}
	return net.DefaultResolver
}

// notPointing returns the names whose DNS does not reach any of ips.
func (s *Server) notPointing(ctx context.Context, names, ips []string) []string {
	var bad []string
	for _, n := range names {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		addrs, err := s.resolver().LookupHost(ctx, n)
		cancel()
		if err != nil || !slices.ContainsFunc(addrs, func(a string) bool { return slices.Contains(ips, a) }) {
			bad = append(bad, n)
		}
	}
	return bad
}

func covers(c Certificate, names []string) bool {
	for _, n := range names {
		ok := slices.Contains(c.Names, n)
		if !ok {
			if i := strings.IndexByte(n, '.'); i > 0 {
				ok = slices.Contains(c.Names, "*"+n[i:])
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// sslLetsEncrypt orders (or reuses) a Let's Encrypt certificate for a site.
func (s *Server) sslLetsEncrypt(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Site     string   `json:"site"`
		Names    []string `json:"names"` // a subset of the site's names; empty = all of them
		Redirect *bool    `json:"redirect_http"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	return s.orderLetsEncrypt(w, r, a.PanelUser, in.Site, in.Names, in.Redirect == nil || *in.Redirect)
}

// siteIssueSSL is the site screen's "free certificate" button: every name of
// the site, with the HTTPS redirect once issued.
func (s *Server) siteIssueSSL(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	return s.orderLetsEncrypt(w, r, a.PanelUser, r.PathValue("site"), nil, true)
}

func (s *Server) orderLetsEncrypt(w http.ResponseWriter, r *http.Request, user, siteName string, wanted []string, redirect bool) error {
	all, doc, err := s.siteNames(r.Context(), user, siteName)
	if err != nil {
		return err
	}
	site := all[0]
	// two taps in a row must not become two orders: ISPmanager lists the first
	// one as pending only after it has been accepted
	key := user + "/" + site
	if _, busy := s.ordering.LoadOrStore(key, struct{}{}); busy {
		return httpx.NewError(http.StatusConflict, "ssl_pending",
			"A certificate for this site is already being issued. Wait for it to finish.")
	}
	defer s.ordering.Delete(key)
	names := all
	if len(wanted) > 0 {
		names = nil
		for _, n := range wanted {
			n = strings.ToLower(strings.TrimSpace(n))
			if !slices.Contains(all, n) {
				return httpx.Validation(map[string]string{"names": n + " is not a name of this site"})
			}
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	certs, err := s.certificates(r.Context(), user)
	if err != nil {
		return err
	}
	for _, c := range certs {
		if c.Kind == "letsencrypt" && c.State == "pending" && (slices.Contains(c.Names, site) || slices.Contains(c.Sites, site)) {
			return httpx.NewError(http.StatusConflict, "ssl_pending",
				"A certificate for this site is already being issued. Wait for it to finish.")
		}
	}
	// a valid certificate that covers the names: put it on the site instead of ordering
	for _, c := range certs {
		if c.Kind != "selfsigned" && c.State == "valid" && covers(c, names) {
			if err := s.record(r, "ssl.assign", site+" / "+c.Name, ispError(s.useCertificate(r.Context(), user, site, c.Name, redirect))); err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"status": "installed", "certificate": c.Name})
			return nil
		}
	}

	ips := strings.Fields(strings.ReplaceAll(doc.Str("ipaddrs"), ",", " "))
	if len(ips) > 0 {
		if bad := s.notPointing(r.Context(), names, ips); len(bad) > 0 {
			return httpx.NewError(http.StatusConflict, "dns_not_pointing",
				"These names do not point at this server yet: "+strings.Join(bad, ", ")+
					". Point their A record at "+ips[0]+" and try again.").
				WithDetails(map[string]any{"names": bad, "ip": ips[0]})
		}
	}

	// the certificate the site works on now: ISPmanager moves the site to its
	// self-signed stand-in for the time of the order, so it is put back right away
	// and the new one replaces it only once issued
	var current string
	if doc.Str("secure") == "on" {
		for _, c := range certs {
			if c.Name == doc.Str("ssl_cert") && c.Kind != "selfsigned" && (c.State == "valid" || c.State == "expiring") {
				current = c.Name
			}
		}
	}

	form, err := s.ISP.Call(r.Context(), "letsencrypt.generate", user, url.Values{"domain_name": {site}})
	if err != nil {
		return ispError(err)
	}
	v := url.Values{
		"domain_name": {site},
		"domain":      {strings.Join(names, " ")},
		"domain_type": {"web"},
		"enable_cert": {"on"},
		"wildcard":    {"off"}, // a wildcard needs a DNS record ISPmanager cannot create here
		"keylen":      {"2048"},
		"crtname":     {form.Str("crtname")},
	}
	if v.Get("crtname") == "" {
		v.Set("crtname", site+"_le")
	}
	email := form.Str("email")
	if p, _ := auth.FromContext(r.Context()); email == "" && p != nil {
		email = p.Email
	}
	if email == "" {
		email = "webmaster@" + site
	}
	v.Set("email", email)
	if err := s.record(r, "ssl.letsencrypt", site, ispError(s.ISP.Do(r.Context(), "letsencrypt.generate", user, v))); err != nil {
		return err
	}
	if current != "" {
		if err := s.ISP.Do(r.Context(), "webdomain.edit", user, url.Values{"elid": {site}, "secure": {"on"}, "ssl_cert": {current}}); err != nil {
			s.Log.Warn("could not put the working certificate back", "site", site, "certificate", current, "error", err)
		}
	}
	s.installWhenIssued(user, site, v.Get("crtname"), redirect, current != "")
	httpx.JSON(w, http.StatusAccepted, map[string]any{"status": "requested", "certificate": v.Get("crtname")})
	return nil
}

// installWhenIssued finishes an order once crt is issued (a few minutes at
// most; given up after 15): the certificate goes on the site if the site was
// kept on its previous one, and HTTP -> HTTPS is turned on if asked. Until then
// the site keeps answering as before, so visitors never meet the self-signed
// stand-in through a redirect.
func (s *Server) installWhenIssued(user, site, crt string, redirect, assign bool) {
	if !redirect && !assign {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 16*time.Minute)
		defer cancel()
		for range 30 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.pollEvery()):
			}
			certs, err := s.certificates(ctx, user)
			if err != nil {
				continue
			}
			for _, c := range certs {
				if c.Name != crt {
					continue
				}
				switch c.State {
				case "pending":
				case "failed":
					return
				default:
					v := url.Values{"elid": {site}}
					if assign {
						v.Set("secure", "on")
						v.Set("ssl_cert", crt)
					}
					if redirect {
						v.Set("redirect_http", "on")
					}
					_ = s.ISP.Do(ctx, "webdomain.edit", user, v)
					return
				}
			}
		}
	}()
}

func (s *Server) pollEvery() time.Duration {
	if s.SSLPoll > 0 {
		return s.SSLPoll
	}
	return 30 * time.Second
}

func (s *Server) useCertificate(ctx context.Context, user, site, crt string, redirect bool) error {
	v := url.Values{"elid": {site}, "secure": {"on"}, "ssl_cert": {crt}}
	if redirect {
		v.Set("redirect_http", "on")
	}
	return s.ISP.Do(ctx, "webdomain.edit", user, v)
}

var certNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

// sslAssign puts one of the hosting's certificates on a site.
func (s *Server) sslAssign(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Site     string `json:"site"`
		Redirect *bool  `json:"redirect_http"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	crt := r.PathValue("cert")
	names, _, err := s.siteNames(r.Context(), a.PanelUser, in.Site)
	if err != nil {
		return err
	}
	certs, err := s.certificates(r.Context(), a.PanelUser)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(certs, func(c Certificate) bool { return c.Name == crt })
	if i < 0 {
		return httpx.NewError(http.StatusNotFound, "not_found", "Certificate not found.")
	}
	c := certs[i]
	switch {
	case c.State == "pending" || c.State == "failed":
		return httpx.NewError(http.StatusConflict, "ssl_not_issued", "This certificate has not been issued.")
	case c.State == "expired":
		return httpx.NewError(http.StatusConflict, "ssl_expired", "This certificate has expired.")
	case c.Kind != "selfsigned" && !covers(c, names[:1]):
		return httpx.NewError(http.StatusConflict, "ssl_names_mismatch", "This certificate is not for "+names[0]+".")
	}
	redirect := in.Redirect != nil && *in.Redirect && c.Kind != "selfsigned"
	if err := s.record(r, "ssl.assign", names[0]+" / "+crt, ispError(s.useCertificate(r.Context(), a.PanelUser, names[0], crt, redirect))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// sslDelete deletes a certificate no site uses.
func (s *Server) sslDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	crt := r.PathValue("cert")
	certs, err := s.certificates(r.Context(), a.PanelUser)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(certs, func(c Certificate) bool { return c.Name == crt })
	if i < 0 {
		return httpx.NewError(http.StatusNotFound, "not_found", "Certificate not found.")
	}
	if len(certs[i].Sites) > 0 {
		return httpx.NewError(http.StatusConflict, "cert_in_use",
			"A site uses this certificate: "+strings.Join(certs[i].Sites, ", ")+". Put another one on it first.")
	}
	if err := s.record(r, "ssl.delete", crt, ispError(s.ISP.Do(r.Context(), "sslcert.delete", a.PanelUser, url.Values{"elid": {crt}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// maxPEM bounds each pasted PEM block (a chain of a few certificates).
const maxPEM = 64 << 10

// checkOwnCertificate validates a customer's certificate, key and chain before
// ISPmanager sees them, so the app can say exactly what is wrong: each problem
// is a code (not_pem, invalid, expired, mismatch, encrypted, too_long) per field.
func checkOwnCertificate(crt, key, chain string, now time.Time) (*x509.Certificate, map[string]string) {
	problems := map[string]string{}
	for field, v := range map[string]string{"certificate": crt, "key": key, "chain": chain} {
		if len(v) > maxPEM {
			problems[field] = "too_long"
		}
	}
	if len(problems) > 0 {
		return nil, problems
	}
	block, _ := pem.Decode([]byte(crt))
	if block == nil || block.Type != "CERTIFICATE" {
		problems["certificate"] = "not_pem"
		return nil, problems
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		problems["certificate"] = "invalid"
		return nil, problems
	}
	if now.After(leaf.NotAfter) {
		problems["certificate"] = "expired"
	}
	if kb, _ := pem.Decode([]byte(key)); kb == nil || !strings.Contains(kb.Type, "PRIVATE KEY") {
		problems["key"] = "not_pem"
	} else if strings.Contains(kb.Type, "ENCRYPTED") || x509.IsEncryptedPEMBlock(kb) { //nolint:staticcheck // detecting legacy encrypted keys only
		problems["key"] = "encrypted"
	} else if _, err := tls.X509KeyPair([]byte(crt), []byte(key)); err != nil {
		problems["key"] = "mismatch"
	}
	if strings.TrimSpace(chain) != "" {
		rest := []byte(chain)
		n := 0
		for {
			var b *pem.Block
			b, rest = pem.Decode(rest)
			if b == nil {
				break
			}
			if b.Type != "CERTIFICATE" {
				problems["chain"] = "invalid"
				break
			}
			if _, err := x509.ParseCertificate(b.Bytes); err != nil {
				problems["chain"] = "invalid"
				break
			}
			n++
		}
		if n == 0 && problems["chain"] == "" {
			problems["chain"] = "not_pem"
		}
	}
	return leaf, problems
}

// sslUpload adds the customer's own certificate, and puts it on a site if one is given.
func (s *Server) sslUpload(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Name        string `json:"name"`
		Certificate string `json:"certificate"`
		Key         string `json:"key"`
		Chain       string `json:"chain"`
		Site        string `json:"site"`
		Redirect    bool   `json:"redirect_http"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	leaf, problems := checkOwnCertificate(in.Certificate, in.Key, in.Chain, time.Now())
	var siteNamesList []string
	if in.Site != "" && len(problems) == 0 {
		siteNamesList, _, err = s.siteNames(r.Context(), a.PanelUser, in.Site)
		if err != nil {
			return err
		}
		if leaf.VerifyHostname(siteNamesList[0]) != nil {
			problems["site"] = "not_for_site"
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" && leaf != nil {
		in.Name = strings.TrimPrefix(leaf.Subject.CommonName, "*.") + "_own"
		if len(leaf.DNSNames) > 0 {
			in.Name = strings.TrimPrefix(leaf.DNSNames[0], "*.") + "_own"
		}
	}
	if !certNameRE.MatchString(in.Name) {
		problems["name"] = "bad_name"
	}
	if len(problems) > 0 {
		return httpx.Validation(problems)
	}
	v := url.Values{"crtname": {in.Name}, "crt": {strings.TrimSpace(in.Certificate)}, "key": {strings.TrimSpace(in.Key)}, "cacrt": {strings.TrimSpace(in.Chain)}}
	if err := s.record(r, "ssl.upload", in.Name, ispError(s.ISP.Do(r.Context(), "sslcert.setcrt", a.PanelUser, v))); err != nil {
		return err
	}
	if siteNamesList != nil {
		if err := s.record(r, "ssl.assign", siteNamesList[0]+" / "+in.Name, ispError(s.useCertificate(r.Context(), a.PanelUser, siteNamesList[0], in.Name, in.Redirect))); err != nil {
			return err
		}
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"name": in.Name, "valid_until": leaf.NotAfter.UTC().Format("2006-01-02")})
	return nil
}
