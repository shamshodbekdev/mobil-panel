//go:build linux

// Command fsagent is the host daemon that performs file operations for the
// mobile panel as the hosting user. See package fsagent for the design.
//
//	fsagent            run the root daemon (systemd)
//	fsagent child      internal: serve one connection on fd 3
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/shamshodbekdev/mobil-panel/internal/fsagent"
	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/worker"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/config"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/logx"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		os.Exit(child())
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fsagent:", err)
		os.Exit(1)
	}
}

func limits(cfg *config.Loader) worker.Limits {
	d := worker.DefaultLimits
	return worker.Limits{
		MaxUpload:     int64(cfg.Int("FSAGENT_MAX_UPLOAD_MB", int(d.MaxUpload>>20), 1, 10240)) << 20,
		MaxEditable:   int64(cfg.Int("FSAGENT_MAX_EDIT_KB", int(d.MaxEditable>>10), 16, 16384)) << 10,
		MaxListing:    cfg.Int("FSAGENT_MAX_LISTING", d.MaxListing, 100, 100_000),
		MaxCopyBytes:  int64(cfg.Int("FSAGENT_MAX_COPY_MB", int(d.MaxCopyBytes>>20), 1, 102400)) << 20,
		MaxEntries:    cfg.Int("FSAGENT_MAX_ENTRIES", d.MaxEntries, 10, 1_000_000),
		MaxRatio:      int64(cfg.Int("FSAGENT_MAX_RATIO", int(d.MaxRatio), 10, 10_000)),
		MaxBatchPaths: d.MaxBatchPaths,
	}
}

var limitKeys = []string{
	"FSAGENT_MAX_UPLOAD_MB", "FSAGENT_MAX_EDIT_KB", "FSAGENT_MAX_LISTING",
	"FSAGENT_MAX_COPY_MB", "FSAGENT_MAX_ENTRIES", "FSAGENT_MAX_RATIO",
}

func child() int {
	cfg := config.New()
	log := logx.New("fsagent-child", cfg.String("LOG_LEVEL", "info"))
	lim := limits(cfg)
	if err := cfg.Err(); err != nil {
		log.Error("config", slog.Any("error", err))
		return 2
	}
	if err := fsagent.RunChild(log, lim); err != nil {
		log.Error("child", slog.Any("error", err))
		return 1
	}
	return 0
}

func run() error {
	cfg := config.New()
	level := cfg.String("LOG_LEVEL", "info")
	socket := cfg.String("FSAGENT_SOCKET", "/run/xosting-fsagent/agent.sock")
	key := cfg.Secret("FSAGENT_KEY", 32)
	group := cfg.Int("FSAGENT_SOCKET_GID", 0, 0, 1<<31-1)
	prefix := cfg.String("FSAGENT_USER_PREFIX", "uxs")
	homeBase := cfg.String("FSAGENT_HOME_BASE", "/var/www")
	maxChildren := cfg.Int("FSAGENT_MAX_CHILDREN", 32, 1, 1024)
	maxPerUser := cfg.Int("FSAGENT_MAX_PER_USER", 4, 1, 64)
	timeout := cfg.Duration("FSAGENT_CHILD_TIMEOUT", 0)
	_ = limits(cfg) // validate now, not on the first request
	if err := cfg.Err(); err != nil {
		return err
	}
	log := logx.New("fsagent", level)
	if os.Geteuid() != 0 {
		return fmt.Errorf("must run as root to switch to hosting users")
	}

	childEnv := []string{"LOG_LEVEL=" + level}
	for _, k := range limitKeys {
		if v, ok := os.LookupEnv(k); ok {
			childEnv = append(childEnv, k+"="+v)
		}
	}

	agent, err := fsagent.New(fsagent.Config{
		Key:          []byte(key),
		HomeBase:     homeBase,
		UserPrefix:   prefix,
		MaxChildren:  maxChildren,
		MaxPerUser:   maxPerUser,
		ChildTimeout: timeout,
		ChildArgs:    []string{"child"},
		ChildEnv:     childEnv,
		Logger:       log,
	})
	if err != nil {
		return err
	}

	_ = os.Remove(socket)
	old := syscall.Umask(0o117)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	syscall.Umask(old)
	if err != nil {
		return err
	}
	if err := os.Chown(socket, 0, group); err != nil {
		return err
	}
	if err := os.Chmod(socket, 0o660); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	log.Info("listening", slog.String("socket", socket), slog.String("group", strconv.Itoa(group)))
	return agent.Serve(ctx, l)
}
