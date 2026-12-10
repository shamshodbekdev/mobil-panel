package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"
)

// ServerOptions tune Serve. Zero values pick safe defaults.
type ServerOptions struct {
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration // 0 = unlimited (streaming uploads); headers are still bounded
	WriteTimeout      time.Duration // 0 = unlimited (streaming downloads)
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

// Serve runs h on l until SIGINT/SIGTERM, then drains in-flight requests.
func Serve(log *slog.Logger, l net.Listener, h http.Handler, opt ServerOptions) error {
	if opt.ReadHeaderTimeout == 0 {
		opt.ReadHeaderTimeout = 10 * time.Second
	}
	if opt.IdleTimeout == 0 {
		opt.IdleTimeout = 90 * time.Second
	}
	if opt.ShutdownTimeout == 0 {
		opt.ShutdownTimeout = 20 * time.Second
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: opt.ReadHeaderTimeout,
		ReadTimeout:       opt.ReadTimeout,
		WriteTimeout:      opt.WriteTimeout,
		IdleTimeout:       opt.IdleTimeout,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(l) }()
	log.Info("listening", slog.String("addr", l.Addr().String()))

	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), opt.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// Health answers liveness probes.
func Health(w http.ResponseWriter, _ *http.Request) {
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
