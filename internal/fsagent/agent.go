//go:build linux

// Package fsagent runs file operations for the panel as the hosting user.
//
// ISPmanager's API cannot copy, extract or upload reliably, and running file
// operations inside the panel container would need root over every customer's
// files. Instead a small host daemon accepts connections on a unix socket and,
// for each one:
//
//  1. reads the handshake (package proto) and verifies its MAC and freshness;
//  2. looks the user up in the system database and checks it is a hosting user
//     (uid >= 1000, configured name prefix, home at <HomeBase>/<user>/data owned
//     by that uid);
//  3. starts a child process of itself with the user's uid, gid and groups, in
//     a new session, with the connection as its only extra descriptor;
//  4. the child sets no_new_privs, confines itself to the home directory with
//     package fsroot and serves one HTTP request on the connection.
//
// The root parent never touches customer files and never parses HTTP; a bug in
// the request handling runs with the customer's privileges, inside their home.
package fsagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/proto"
)

// Config of the root daemon.
type Config struct {
	Key          []byte
	HomeBase     string // /var/www
	UserPrefix   string // uxs
	MinUID       int
	MaxChildren  int           // across all users
	MaxPerUser   int           // a single customer cannot take every slot
	ChildTimeout time.Duration // hard limit for one request (large uploads included)
	QueueWait    time.Duration // how long a request may wait for a free slot
	Executable   string        // path re-executed as the child; default /proc/self/exe
	ChildArgs    []string      // arguments that select child mode
	ChildEnv     []string      // limits passed to the child
	Logger       *slog.Logger

	// lookup is replaced in tests.
	lookup func(name string) (*Identity, error)
}

// Identity is a validated hosting user.
type Identity struct {
	Name   string
	UID    uint32
	GID    uint32
	Groups []uint32
	Home   string
}

// Agent accepts connections and hands each to a confined child.
type Agent struct {
	cfg    Config
	verify *proto.Verifier
	slots  chan struct{}

	mu      sync.Mutex
	perUser map[string]*userSlots
	wg      sync.WaitGroup
}

// New returns an Agent.
func New(cfg Config) (*Agent, error) {
	if len(cfg.Key) < 32 {
		return nil, errors.New("fsagent: key must be at least 32 bytes")
	}
	if cfg.HomeBase == "" {
		cfg.HomeBase = "/var/www"
	}
	if cfg.MinUID < 1000 {
		cfg.MinUID = 1000
	}
	if cfg.MaxChildren <= 0 {
		cfg.MaxChildren = 32
	}
	if cfg.MaxPerUser <= 0 {
		cfg.MaxPerUser = 4
	}
	if cfg.ChildTimeout <= 0 {
		cfg.ChildTimeout = 30 * time.Minute
	}
	if cfg.QueueWait <= 0 {
		cfg.QueueWait = 10 * time.Second
	}
	if cfg.Executable == "" {
		cfg.Executable = "/proc/self/exe"
	}
	if cfg.lookup == nil {
		cfg.lookup = func(name string) (*Identity, error) { return lookupUser(cfg, name) }
	}
	return &Agent{
		cfg:     cfg,
		verify:  proto.NewVerifier(cfg.Key),
		slots:   make(chan struct{}, cfg.MaxChildren),
		perUser: map[string]*userSlots{},
	}, nil
}

// ErrNotHostingUser means the named account is not one the agent serves.
var ErrNotHostingUser = errors.New("fsagent: not a hosting user")

func lookupUser(cfg Config, name string) (*Identity, error) {
	if !proto.UserRE.MatchString(name) || !strings.HasPrefix(name, cfg.UserPrefix) {
		return nil, ErrNotHostingUser
	}
	u, err := user.Lookup(name)
	if err != nil {
		return nil, ErrNotHostingUser
	}
	uid, err1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, err2 := strconv.ParseUint(u.Gid, 10, 32)
	if err1 != nil || err2 != nil || uid < uint64(cfg.MinUID) || gid == 0 {
		return nil, ErrNotHostingUser
	}
	home := filepath.Join(cfg.HomeBase, name, "data")
	if filepath.Clean(u.HomeDir) != home {
		return nil, ErrNotHostingUser
	}
	var st syscall.Stat_t
	if err := syscall.Lstat(home, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFDIR || uint64(st.Uid) != uid {
		return nil, ErrNotHostingUser
	}
	id := &Identity{Name: name, UID: uint32(uid), GID: uint32(gid), Home: home}
	gids, err := u.GroupIds()
	if err == nil {
		for _, g := range gids {
			if n, err := strconv.ParseUint(g, 10, 32); err == nil && n != 0 {
				id.Groups = append(id.Groups, uint32(n))
			}
		}
	}
	return id, nil
}

// take reserves a global slot and one of the user's slots, waiting up to
// QueueWait: requests from one phone arrive in bursts and a child may still be
// exiting when the next request of the same screen comes in.
func (a *Agent) take(ctx context.Context, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, a.cfg.QueueWait)
	defer cancel()

	a.mu.Lock()
	sem, ok := a.perUser[name]
	if !ok {
		sem = &userSlots{ch: make(chan struct{}, a.cfg.MaxPerUser)}
		a.perUser[name] = sem
	}
	sem.refs++
	a.mu.Unlock()

	select {
	case sem.ch <- struct{}{}:
	case <-ctx.Done():
		a.unref(name, sem)
		return false
	}
	select {
	case a.slots <- struct{}{}:
		return true
	case <-ctx.Done():
		<-sem.ch
		a.unref(name, sem)
		return false
	}
}

func (a *Agent) unref(name string, sem *userSlots) {
	a.mu.Lock()
	sem.refs--
	if sem.refs == 0 {
		delete(a.perUser, name)
	}
	a.mu.Unlock()
}

func (a *Agent) give(name string) {
	<-a.slots
	a.mu.Lock()
	sem := a.perUser[name]
	a.mu.Unlock()
	<-sem.ch
	a.unref(name, sem)
}

type userSlots struct {
	ch   chan struct{}
	refs int // waiting or running requests; the entry is dropped at zero
}

// Serve accepts connections until ctx ends, then waits for running children.
func (a *Agent) Serve(ctx context.Context, l *net.UnixListener) error {
	go func() { <-ctx.Done(); l.Close() }()
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				a.wg.Wait()
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.handle(ctx, conn)
		}()
	}
}

const refusal = "HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s"

func reject(conn net.Conn, status int, code string) {
	body := fmt.Sprintf(`{"error":{"code":%q,"message":"file service refused the request"}}`, code)
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintf(conn, refusal, status, httpStatusText(status), len(body), body)
}

func httpStatusText(s int) string {
	switch s {
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 503:
		return "Service Unavailable"
	}
	return "Error"
}

func (a *Agent) handle(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	log := a.cfg.Logger

	// the panel is a local, trusted peer: a slow handshake is a bug or an attack
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	hello, err := proto.Read(conn)
	if err != nil {
		log.Warn("handshake unreadable", slog.Any("error", err))
		return
	}
	if err := a.verify.Verify(hello); err != nil {
		log.Warn("handshake rejected", slog.String("user", hello.User))
		reject(conn, 401, "handshake_rejected")
		return
	}
	id, err := a.cfg.lookup(hello.User)
	if err != nil {
		log.Warn("not a hosting user", slog.String("user", hello.User))
		reject(conn, 403, "unknown_user")
		return
	}
	if !a.take(ctx, id.Name) {
		reject(conn, 503, "busy")
		return
	}
	defer a.give(id.Name)
	_ = conn.SetReadDeadline(time.Time{})

	f, err := conn.File() // a duplicate descriptor for the child
	if err != nil {
		log.Error("dup connection", slog.Any("error", err))
		return
	}
	defer f.Close()

	cctx, cancel := context.WithTimeout(ctx, a.cfg.ChildTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, a.cfg.Executable, a.cfg.ChildArgs...)
	cmd.Env = append([]string{
		"PATH=/usr/bin:/bin",
		"HOME=" + id.Home,
		"FSAGENT_HOME=" + id.Home,
		"FSAGENT_USER=" + id.Name,
	}, a.cfg.ChildEnv...)
	cmd.Dir = "/"
	cmd.ExtraFiles = []*os.File{f} // fd 3
	cmd.Stdout = nil
	cmd.Stderr = os.Stderr // JSON log lines end up in the agent's journal
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: id.UID, Gid: id.GID, Groups: id.Groups},
		Setsid:     true,
		Pdeathsig:  syscall.SIGKILL,
	}
	cmd.WaitDelay = 5 * time.Second

	start := time.Now()
	err = cmd.Run()
	attrs := []any{slog.String("user", id.Name), slog.Duration("took", time.Since(start))}
	if err != nil {
		log.Warn("child failed", append(attrs, slog.Any("error", err))...)
		return
	}
	log.Debug("child done", attrs...)
}
