package panel

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// Site is a web domain as the app shows it in lists.
type Site struct {
	Name       string `json:"name"`
	DocRoot    string `json:"docroot"`
	Active     bool   `json:"active"`
	PHPVersion string `json:"php_version"`
	PHPMode    string `json:"php_mode"`
	Handler    string `json:"handler"`
	SSL        bool   `json:"ssl"`
}

func (s *Server) siteList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	rows, err := s.ISP.List(r.Context(), "webdomain", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	out := make([]Site, 0, len(rows))
	for _, row := range rows {
		_, noSSL := row["ssl_not_used"]
		out = append(out, Site{
			Name:       row["name"],
			DocRoot:    row["docroot"],
			Active:     row.On("active"),
			PHPVersion: row["php_version"],
			PHPMode:    row["php_mode"],
			Handler:    row["handler"],
			SSL:        !noSSL,
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

// SiteDetail is the settings screen of one site.
type SiteDetail struct {
	Name         string          `json:"name"`
	Aliases      string          `json:"aliases"`
	Home         string          `json:"home"`
	Active       bool            `json:"active"`
	PHPMode      string          `json:"php_mode"`
	PHPVersion   string          `json:"php_version"`
	PHPVersions  []ispmgr.Option `json:"php_versions"`
	SSLCert      string          `json:"ssl_cert"`
	SSL          bool            `json:"ssl"`
	RedirectHTTP bool            `json:"redirect_http"`
	HSTS         bool            `json:"hsts"`
	RedirectWWW  string          `json:"redirect_www"`
	Gzip         bool            `json:"gzip"`
	Cache        bool            `json:"cache"`
}

func (s *Server) siteForm(r *http.Request, user, name string) (ispmgr.Doc, error) {
	d, ok := domain(name)
	if !ok {
		return nil, httpx.NewError(http.StatusNotFound, "not_found", "Site not found.")
	}
	doc, err := s.ISP.Call(r.Context(), "webdomain.edit", user, url.Values{"elid": {d}})
	if err != nil {
		return nil, ispError(err)
	}
	return doc, nil
}

func (s *Server) siteGet(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	doc, err := s.siteForm(r, a.PanelUser, r.PathValue("site"))
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, SiteDetail{
		Name:         doc.Str("name"),
		Aliases:      doc.Str("aliases"),
		Home:         doc.Str("home"),
		Active:       doc.Str("active") != "off",
		PHPMode:      doc.Str("php_mode"),
		PHPVersion:   doc.Str("php_lsapi_version"),
		PHPVersions:  doc.Options("php_lsapi_version"),
		SSLCert:      doc.Str("ssl_cert"),
		SSL:          doc.Str("secure") == "on",
		RedirectHTTP: doc.Str("redirect_http") == "on",
		HSTS:         doc.Str("hsts") == "on",
		RedirectWWW:  doc.Str("redirect_www"),
		Gzip:         doc.Str("srv_gzip") == "on",
		Cache:        doc.Str("srv_cache") == "on",
	})
	return nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// DefaultPHPVersion is the PHP of a new site when none is chosen. The customer
// can change it on the site's page.
const DefaultPHPVersion = "7.4"

func (s *Server) siteCreate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Name       string `json:"name"`
		PHPVersion string `json:"php_version"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name, ok := domain(in.Name)
	if !ok {
		return httpx.Validation(map[string]string{"name": "enter a domain such as example.uz"})
	}
	if in.PHPVersion != "" && !phpRE.MatchString(in.PHPVersion) {
		return httpx.Validation(map[string]string{"php_version": "unknown PHP version"})
	}

	// start from ISPmanager's defaults for a new site, then set what the app chose
	form, err := s.ISP.Call(r.Context(), "webdomain.edit", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	v := form.Values()
	v.Set("name", name)
	v.Set("aliases", "www."+name)
	v.Set("home", "www/"+name)
	v.Set("email", "webmaster@"+name)
	v.Set("php", "on")
	v.Set("php_mode", "php_mode_lsapi")
	if in.PHPVersion != "" {
		if !slices.ContainsFunc(form.Options("php_lsapi_version"), func(o ispmgr.Option) bool { return o.Key == in.PHPVersion }) {
			return httpx.Validation(map[string]string{"php_version": "this PHP version is not available"})
		}
		v.Set("php_lsapi_version", in.PHPVersion)
	} else if slices.ContainsFunc(form.Options("php_lsapi_version"), func(o ispmgr.Option) bool { return o.Key == DefaultPHPVersion }) {
		// ISPmanager would pick the newest; most customer code still targets 7.4
		v.Set("php_lsapi_version", DefaultPHPVersion)
	}
	err = s.record(r, "site.create", name, ispError(s.ISP.Do(r.Context(), "webdomain.edit", a.PanelUser, v)))
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"name": name})
	return nil
}

func (s *Server) siteUpdate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		PHPVersion   *string `json:"php_version"`
		RedirectHTTP *bool   `json:"redirect_http"`
		HSTS         *bool   `json:"hsts"`
		RedirectWWW  *string `json:"redirect_www"`
		Gzip         *bool   `json:"gzip"`
		Cache        *bool   `json:"cache"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	doc, err := s.siteForm(r, a.PanelUser, r.PathValue("site"))
	if err != nil {
		return err
	}
	name := doc.Str("name")

	// only the changed fields are sent: ISPmanager keeps the others
	v := url.Values{"elid": {name}}
	if in.PHPVersion != nil {
		if !slices.ContainsFunc(doc.Options("php_lsapi_version"), func(o ispmgr.Option) bool { return o.Key == *in.PHPVersion }) {
			return httpx.Validation(map[string]string{"php_version": "this PHP version is not available"})
		}
		v.Set("php_lsapi_version", *in.PHPVersion)
	}
	if in.RedirectWWW != nil {
		if !slices.Contains([]string{"off_www", "to_www", "from_www"}, *in.RedirectWWW) {
			return httpx.Validation(map[string]string{"redirect_www": "choose off_www, to_www or from_www"})
		}
		v.Set("redirect_www", *in.RedirectWWW)
	}
	if in.RedirectHTTP != nil || in.HSTS != nil {
		if doc.Str("secure") != "on" && ((in.RedirectHTTP != nil && *in.RedirectHTTP) || (in.HSTS != nil && *in.HSTS)) {
			return httpx.NewError(http.StatusConflict, "ssl_required", "Turn on SSL for this site first.")
		}
	}
	if in.RedirectHTTP != nil {
		v.Set("redirect_http", onOff(*in.RedirectHTTP))
	}
	if in.HSTS != nil {
		v.Set("hsts", onOff(*in.HSTS))
	}
	if in.Gzip != nil {
		v.Set("srv_gzip", onOff(*in.Gzip))
	}
	if in.Cache != nil {
		v.Set("srv_cache", onOff(*in.Cache))
	}
	if len(v) == 1 {
		return httpx.Validation(map[string]string{"request": "nothing to change"})
	}
	if err := s.record(r, "site.update", name, ispError(s.ISP.Do(r.Context(), "webdomain.edit", a.PanelUser, v))); err != nil {
		return err
	}
	return s.siteGet(w, r)
}

func (s *Server) siteAction(w http.ResponseWriter, r *http.Request, fn, action string) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	name, ok := domain(r.PathValue("site"))
	if !ok {
		return httpx.NewError(http.StatusNotFound, "not_found", "Site not found.")
	}
	if err := s.record(r, action, name, ispError(s.ISP.Do(r.Context(), fn, a.PanelUser, url.Values{"elid": {name}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) siteDelete(w http.ResponseWriter, r *http.Request) error {
	return s.siteAction(w, r, "webdomain.delete", "site.delete")
}

func (s *Server) siteSuspend(w http.ResponseWriter, r *http.Request) error {
	return s.siteAction(w, r, "webdomain.suspend", "site.suspend")
}

func (s *Server) siteResume(w http.ResponseWriter, r *http.Request) error {
	return s.siteAction(w, r, "webdomain.resume", "site.resume")
}

// siteIssueSSL orders a Let's Encrypt certificate for the site and its www alias
// and switches the site to it. Issuance needs the domain to point at the server.
func (s *Server) siteIssueSSL(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	name, ok := domain(r.PathValue("site"))
	if !ok {
		return httpx.NewError(http.StatusNotFound, "not_found", "Site not found.")
	}
	form, err := s.ISP.Call(r.Context(), "letsencrypt.generate", a.PanelUser, url.Values{"domain_name": {name}})
	if err != nil {
		return ispError(err)
	}
	v := form.Values()
	v.Set("domain_name", name)
	v.Set("enable_cert", "on")
	if v.Get("crtname") == "" {
		v.Set("crtname", name)
	}
	if p, _ := auth.FromContext(r.Context()); p != nil && p.Email != "" && v.Get("email") == "" {
		v.Set("email", p.Email)
	}
	err = s.record(r, "site.ssl", name, ispError(s.ISP.Do(r.Context(), "letsencrypt.generate", a.PanelUser, v)))
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{
		"status":  "requested",
		"message": "The certificate is being issued; it usually takes a few minutes.",
	})
	return nil
}
