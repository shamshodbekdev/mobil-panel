// Command gateway is the edge of the mobile panel's backend.
package main

import (
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/shamshodbekdev/mobil-panel/internal/gateway"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/config"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/logx"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.New()
	var (
		addr        = cfg.String("GATEWAY_ADDR", ":8080")
		level       = cfg.String("LOG_LEVEL", "info")
		jwtSecret   = cfg.Secret("JWT_SECRET", 32)
		jwtIssuer   = cfg.String("JWT_ISSUER", "xosting-auth")
		jwtAudience = cfg.String("JWT_AUDIENCE", "xosting-api")
		panelURL    = cfg.URL("PANEL_URL", "http://panel:8080")
		insightsURL = cfg.URL("INSIGHTS_URL", "http://insights:8000")
		perMinute   = cfg.Int("RATE_PER_MINUTE", 300, 10, 100_000)
		burst       = cfg.Int("RATE_BURST", 60, 1, 10_000)
		heavyPerMin = cfg.Int("HEAVY_RATE_PER_MINUTE", 30, 1, 10_000)
		ipPerMinute = cfg.Int("IP_RATE_PER_MINUTE", 600, 10, 100_000)
	)
	if err := cfg.Err(); err != nil {
		return err
	}
	log := logx.New("gateway", level)

	pu, _ := url.Parse(panelURL)
	iu, _ := url.Parse(insightsURL)
	g := gateway.New(gateway.Options{
		Routes: []gateway.Route{
			{Prefix: "/api/panel/", Upstream: pu, Heavy: []string{"/files/upload", "/files/zip", "/files/extract", "/files/copy", "/ssl", "/ssl/letsencrypt", "/ssl/certificates", "/phpmyadmin"}, Public: []string{"/api/panel/v1/dbadmin/"}},
			{Prefix: "/api/insights/", Upstream: iu},
		},
		Verifier:     auth.NewVerifier(jwtSecret, jwtIssuer, jwtAudience),
		Limiter:      gateway.NewLimiter(perMinute, burst),
		HeavyLimiter: gateway.NewLimiter(heavyPerMin, heavyPerMin/3+1),
		IPLimiter:    gateway.NewLimiter(ipPerMinute, ipPerMinute/4),
		Log:          log,
	})

	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return httpx.Serve(log, l, g.Handler(), httpx.ServerOptions{})
}
