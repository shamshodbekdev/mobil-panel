// Package gateway is the edge of the mobile panel's backend.
//
// It is the only service nginx talks to. It verifies the access token before
// anything reaches a service, rate-limits per user (and per address for
// unauthenticated traffic), and routes /api/<service>/... to the service with
// the prefix stripped. Services verify the token again: the gateway is a first
// line, not the only one.
package gateway

import (
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// Route maps a path prefix to an upstream.
type Route struct {
	Prefix   string // "/api/panel/"
	Upstream *url.URL
	// Heavy routes (uploads, archives) draw from a smaller bucket.
	Heavy []string
	// Public are path prefixes reached by plain browser navigation (GET, no token),
	// such as one-time links whose ticket is the credential. Only the per-address
	// limit applies.
	Public []string
}

// Options configure the gateway.
type Options struct {
	Routes       []Route
	Verifier     *auth.Verifier
	Limiter      *Limiter // per user
	HeavyLimiter *Limiter // per user, uploads and archive operations
	IPLimiter    *Limiter // per address, before authentication
	Log          *slog.Logger
}

// Gateway is the edge handler.
type Gateway struct {
	opt     Options
	proxies []proxy
}

type proxy struct {
	route Route
	rp    *httputil.ReverseProxy
}

// New builds the gateway.
func New(opt Options) *Gateway {
	g := &Gateway{opt: opt}
	for _, rt := range opt.Routes {
		rt := rt
		rp := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(rt.Upstream)
				pr.Out.URL.Path = "/" + strings.TrimPrefix(pr.In.URL.Path, rt.Prefix)
				pr.Out.URL.RawPath = ""
				// the one address the gateway vouches for (Rewrite drops client X-Forwarded-*)
				pr.Out.Header.Set("X-Forwarded-For", pr.In.Header.Get("X-Real-IP"))
				pr.Out.Header.Set("X-Forwarded-Proto", "https")
				pr.Out.Header.Set(httpx.RequestIDHeader, pr.In.Header.Get(httpx.RequestIDHeader))
			},
			FlushInterval: -1, // stream downloads as they come
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				opt.Log.Warn("upstream error", slog.String("prefix", rt.Prefix), slog.Any("error", err))
				httpx.JSON(w, http.StatusBadGateway, map[string]any{"error": httpx.NewError(http.StatusBadGateway,
					"upstream_unavailable", "The service is temporarily unavailable.")})
			},
			ModifyResponse: func(resp *http.Response) error {
				resp.Header.Del("Server")
				return nil
			},
		}
		g.proxies = append(g.proxies, proxy{route: rt, rp: rp})
	}
	return g
}

func (g *Gateway) clientIP(r *http.Request) string {
	// nginx on the same host sets X-Real-IP; the gateway listens on 127.0.0.1 only
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func limited(w http.ResponseWriter, wait time.Duration) {
	secs := int(wait.Seconds()) + 1
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	httpx.JSON(w, http.StatusTooManyRequests, map[string]any{"error": httpx.ErrRateLimited})
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		httpx.Health(w, r)
		return
	}
	var p *proxy
	for i := range g.proxies {
		if strings.HasPrefix(r.URL.Path, g.proxies[i].route.Prefix) {
			p = &g.proxies[i]
			break
		}
	}
	if p == nil {
		httpx.JSON(w, http.StatusNotFound, map[string]any{"error": httpx.ErrNotFound})
		return
	}
	// "/api/panel/../insights" must not be resolved by an upstream into another route
	if strings.Contains(r.URL.Path, "/../") || strings.Contains(r.URL.Path, "/./") || strings.HasSuffix(r.URL.Path, "/..") {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": httpx.ErrBadRequest})
		return
	}

	ip := g.clientIP(r)
	if ok, wait := g.opt.IPLimiter.Allow(ip); !ok {
		limited(w, wait)
		return
	}

	for _, prefix := range p.route.Public {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, prefix) {
			r.Header.Set("X-Real-IP", ip)
			p.rp.ServeHTTP(w, r)
			return
		}
	}

	raw := auth.BearerToken(r)
	if raw == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="xosting"`)
		httpx.JSON(w, http.StatusUnauthorized, map[string]any{"error": httpx.ErrUnauthorized})
		return
	}
	principal, err := g.opt.Verifier.Verify(raw)
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="xosting", error="invalid_token"`)
		httpx.JSON(w, http.StatusUnauthorized, map[string]any{"error": httpx.NewError(http.StatusUnauthorized,
			"token_not_valid", "The access token is invalid or expired.")})
		return
	}

	limiter := g.opt.Limiter
	for _, suffix := range p.route.Heavy {
		if strings.HasSuffix(r.URL.Path, suffix) && r.Method != http.MethodGet {
			limiter = g.opt.HeavyLimiter
			break
		}
	}
	if ok, wait := limiter.Allow(principal.UserID); !ok {
		limited(w, wait)
		return
	}

	r.Header.Set("X-Real-IP", ip)
	p.rp.ServeHTTP(w, r)
}

// Handler returns the gateway with the platform middleware.
func (g *Gateway) Handler() http.Handler {
	return httpx.Chain(g,
		httpx.RequestID,
		httpx.Recover(g.opt.Log),
		httpx.AccessLog(g.opt.Log),
	)
}
