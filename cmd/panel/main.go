// Command panel serves the mobile panel API.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/shamshodbekdev/mobil-panel/internal/audit"
	"github.com/shamshodbekdev/mobil-panel/internal/dbadmin"
	"github.com/shamshodbekdev/mobil-panel/internal/fsclient"
	"github.com/shamshodbekdev/mobil-panel/internal/hosting"
	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/panel"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/config"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/logx"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "panel:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.New()
	var (
		addr        = cfg.String("PANEL_ADDR", ":8080")
		level       = cfg.String("LOG_LEVEL", "info")
		jwtSecret   = cfg.Secret("JWT_SECRET", 32)
		jwtIssuer   = cfg.String("JWT_ISSUER", "xosting-auth")
		jwtAudience = cfg.String("JWT_AUDIENCE", "xosting-api")
		hostingURL  = cfg.URL("HOSTING_SERVICE_URL", "http://hosting-service:8000")
		ispURL      = cfg.URL("ISPMANAGER_URL", "")
		ispUser     = cfg.Required("ISPMANAGER_USERNAME")
		ispPass     = cfg.Secret("ISPMANAGER_PASSWORD", 8)
		ispTLS      = cfg.Bool("ISPMANAGER_VERIFY_TLS", false)
		ispParallel = cfg.Int("ISPMANAGER_MAX_CONCURRENT", 8, 1, 64)
		socket      = cfg.String("FSAGENT_SOCKET", "/run/xosting-fsagent/agent.sock")
		fsKey       = cfg.Secret("FSAGENT_KEY", 32)
		redisURL    = cfg.Endpoint("REDIS_URL", "redis", "rediss")
		stream      = cfg.String("AUDIT_STREAM", "panel.audit")
		maxUpload   = cfg.Int("MAX_UPLOAD_MB", 512, 1, 10240)
		proxies     = cfg.List("TRUSTED_PROXIES", []string{"127.0.0.1/32", "172.16.0.0/12"})
		pmaURL      = cfg.String("PHPMYADMIN_URL", "") // https://m.example.com/dbadmin/; empty turns it off
	)
	if err := cfg.Err(); err != nil {
		return err
	}
	log := logx.New("panel", level)

	var trusted []*net.IPNet
	for _, c := range proxies {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return fmt.Errorf("TRUSTED_PROXIES: %w", err)
		}
		trusted = append(trusted, n)
	}

	var pub audit.Publisher = audit.Nop{}
	if redisURL != "" {
		opt, err := redis.ParseURL(redisURL)
		if err != nil {
			return fmt.Errorf("REDIS_URL: %w", err)
		}
		rdb := redis.NewClient(opt)
		defer rdb.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := rdb.Ping(ctx).Err(); err != nil {
			log.Warn("redis not reachable yet; audit events will be retried per request", "error", err)
		}
		cancel()
		pub = audit.NewStream(rdb, stream, 200_000, log)
	}

	isp := ispmgr.New(ispmgr.Options{
		BaseURL: ispURL, Username: ispUser, Password: ispPass, VerifyTLS: ispTLS,
		MaxConcurrent: ispParallel, Timeout: 60 * time.Second, Logger: log,
	})
	var pma panel.DBAdmin
	if pmaURL != "" {
		o, err := dbadmin.New(dbadmin.Options{ISPURL: ispURL, VerifyISP: ispTLS, PMAURL: pmaURL, Admin: isp})
		if err != nil {
			return err
		}
		pma = o
	}

	srv := panel.New(panel.Deps{
		ISP:            isp,
		DBAdmin:        pma,
		Accounts:       hosting.New(hostingURL, 10*time.Second, 30*time.Second),
		Files:          fsclient.New(socket, []byte(fsKey)),
		Audit:          pub,
		Verifier:       auth.NewVerifier(jwtSecret, jwtIssuer, jwtAudience),
		Log:            log,
		MaxUpload:      int64(maxUpload) << 20,
		TrustedProxies: trusted,
	})

	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	// no read/write timeouts: uploads and downloads stream; headers stay bounded
	return httpx.Serve(log, l, srv.Handler(), httpx.ServerOptions{})
}
