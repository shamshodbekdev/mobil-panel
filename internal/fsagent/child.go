//go:build linux

package fsagent

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/fsroot"
	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/worker"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// Protected lists top-level entries of a home directory that ISPmanager manages:
// their contents belong to the customer, but they cannot be renamed or deleted.
var Protected = []string{"www", "logs", "email", "mod-tmp", "tmp", "php-bin", ".cagefs", ".cl.selector"}

// RunChild serves one request on fd 3 as the current (unprivileged) user.
func RunChild(log *slog.Logger, lim worker.Limits) error {
	if os.Getuid() == 0 || os.Geteuid() == 0 {
		return errors.New("fsagent child must not run as root")
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	// no core dumps of customer data
	_ = unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{Cur: 0, Max: 0})
	_ = unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 256, Max: 256})

	home := os.Getenv("FSAGENT_HOME")
	root, err := fsroot.Open(home, Protected)
	if err != nil {
		return err
	}
	defer root.Close()

	f := os.NewFile(3, "conn")
	conn, err := net.FileConn(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("connection: %w", err)
	}

	log = log.With(slog.String("user", os.Getenv("FSAGENT_USER")))
	h := httpx.Chain(worker.New(root, lim, log), httpx.Recover(log))
	srv := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Connection", "close"); h.ServeHTTP(w, r) }),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	l := &oneConn{conn: conn, done: make(chan struct{})}
	srv.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateClosed || s == http.StateHijacked {
			l.finish()
		}
	}
	err = srv.Serve(l)
	if errors.Is(err, errDone) {
		return nil
	}
	return err
}

var errDone = errors.New("connection served")

// oneConn is a listener that yields a single connection, then ends Serve once
// that connection is closed.
type oneConn struct {
	conn net.Conn
	once sync.Once
	end  sync.Once
	done chan struct{}
}

func (o *oneConn) Accept() (net.Conn, error) {
	var c net.Conn
	o.once.Do(func() { c = o.conn })
	if c != nil {
		return c, nil
	}
	<-o.done
	return nil, errDone
}

func (o *oneConn) finish()        { o.end.Do(func() { close(o.done) }) }
func (o *oneConn) Close() error   { o.finish(); return nil }
func (o *oneConn) Addr() net.Addr { return o.conn.LocalAddr() }
