//go:build linux

package fsagent

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/worker"
	"github.com/shamshodbekdev/mobil-panel/internal/fsclient"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// The test binary doubles as the child: the agent re-executes it with FSAGENT_HOME set.
func TestMain(m *testing.M) {
	if os.Getenv("FSAGENT_HOME") != "" {
		log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
		if err := RunChild(log, worker.DefaultLimits); err != nil {
			log.Error("child", slog.Any("error", err))
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const (
	aliceUID = 65534 // nobody
	bobUID   = 65533
)

var key = []byte("integration-key-integration-key-123")

type env struct {
	base   string
	alice  string
	bob    string
	socket string
	client *fsclient.Client
}

func start(t *testing.T) *env {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root to switch users")
	}
	base, err := os.MkdirTemp("/tmp", "fsagent-it-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	must(t, os.Chmod(base, 0o755))

	// a copy of this binary that unprivileged users may execute
	self, err := os.Executable()
	must(t, err)
	bin := filepath.Join(base, "fsagent.test")
	data, err := os.ReadFile(self)
	must(t, err)
	must(t, os.WriteFile(bin, data, 0o755))

	e := &env{base: base, alice: filepath.Join(base, "alice"), bob: filepath.Join(base, "bob"), socket: filepath.Join(base, "agent.sock")}
	for _, h := range []struct {
		dir string
		uid int
	}{{e.alice, aliceUID}, {e.bob, bobUID}} {
		must(t, os.MkdirAll(filepath.Join(h.dir, "www"), 0o700))
		must(t, os.Chown(h.dir, h.uid, h.uid))
		must(t, os.Chown(filepath.Join(h.dir, "www"), h.uid, h.uid))
		must(t, os.Chmod(h.dir, 0o700))
	}
	must(t, os.WriteFile(filepath.Join(e.bob, "secret.txt"), []byte("bob only"), 0o600))
	must(t, os.Chown(filepath.Join(e.bob, "secret.txt"), bobUID, bobUID))
	// alice plants an absolute link to bob's file in her own home
	must(t, os.Symlink(filepath.Join(e.bob, "secret.txt"), filepath.Join(e.alice, "steal")))
	must(t, os.Lchown(filepath.Join(e.alice, "steal"), aliceUID, aliceUID))

	identities := map[string]*Identity{
		"uxsalice": {Name: "uxsalice", UID: aliceUID, GID: aliceUID, Home: e.alice},
		"uxsbob":   {Name: "uxsbob", UID: bobUID, GID: bobUID, Home: e.bob},
	}
	agent, err := New(Config{
		Key:        key,
		Executable: bin,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		MaxPerUser: 2,
		lookup: func(name string) (*Identity, error) {
			if id, ok := identities[name]; ok {
				return id, nil
			}
			return nil, ErrNotHostingUser
		},
	})
	must(t, err)

	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: e.socket, Net: "unix"})
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = agent.Serve(ctx, l); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	e.client = fsclient.New(e.socket, key)
	return e
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func code(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func owner(t *testing.T, p string) int {
	t.Helper()
	var st syscall.Stat_t
	must(t, syscall.Lstat(p, &st))
	return int(st.Uid)
}

func TestFileOperationsRunAsTheHostingUser(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	c := e.client
	const u = "uxsalice"

	n, err := c.Write(ctx, u, "/www/index.php", strings.NewReader("<?php echo 'hi';"), 16, false)
	if err != nil || n != 16 {
		t.Fatalf("write: %d %v", n, err)
	}
	if got := owner(t, filepath.Join(e.alice, "www/index.php")); got != aliceUID {
		t.Fatalf("file owned by uid %d, want %d: the child did not drop privileges", got, aliceUID)
	}

	txt, err := c.ReadText(ctx, u, "/www/index.php")
	if err != nil || txt.Content != "<?php echo 'hi';" {
		t.Fatalf("read text: %+v %v", txt, err)
	}

	must(t, c.Mkdir(ctx, u, "/www/blog/assets", true))
	must(t, c.Copy(ctx, u, "/www/index.php", "/www/blog/index.php"))
	must(t, c.Rename(ctx, u, "/www/blog/index.php", "/www/blog/home.php"))
	must(t, c.Chmod(ctx, u, "/www/blog/home.php", "600"))

	list, err := c.List(ctx, u, "/www/blog")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, en := range list.Entries {
		names[en.Name] = en.Mode
	}
	if names["home.php"] != "0600" || names["assets"] == "" {
		t.Fatalf("listing = %+v", list.Entries)
	}

	zipPath, err := c.Zip(ctx, u, []string{"/www/blog"}, "/blog-backup")
	if err != nil || zipPath != "/blog-backup.zip" {
		t.Fatalf("zip: %q %v", zipPath, err)
	}
	files, err := c.Extract(ctx, u, zipPath, "/restore", false)
	if err != nil || files != 1 {
		t.Fatalf("extract: %d %v", files, err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.alice, "restore/blog/home.php")); string(b) != "<?php echo 'hi';" {
		t.Fatalf("restored content %q", b)
	}

	resp, err := c.Download(ctx, u, "/blog-backup.zip")
	must(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.HasPrefix(body, []byte("PK")) || resp.Header.Get("Content-Disposition") == "" {
		t.Fatalf("download: %d bytes, headers %v", len(body), resp.Header)
	}

	res, err := c.Delete(ctx, u, []string{"/restore", "/blog-backup.zip", "/www"})
	must(t, err)
	if res[0].Error != "" || res[1].Error != "" || res[2].Error != "protected" {
		t.Fatalf("delete results = %+v", res)
	}
	// nothing deleted at all: the reason comes back as the error itself
	_, err = c.Delete(ctx, u, []string{"/www"})
	var denied *httpx.Error
	if !errors.As(err, &denied) || denied.Status != 403 || denied.Code != "protected" {
		t.Fatalf("deleting only /www: %v", err)
	}
}

func TestOneCustomerCannotReachAnother(t *testing.T) {
	e := start(t)
	ctx := context.Background()

	// through a planted absolute symlink
	if _, err := e.client.ReadText(ctx, "uxsalice", "/steal"); code(err) != "outside_home" {
		t.Fatalf("symlink read: %v", err)
	}
	// copying a link copies the link, never the content it points to
	must(t, e.client.Copy(ctx, "uxsalice", "/steal", "/copied"))
	if _, err := e.client.ReadText(ctx, "uxsalice", "/copied"); code(err) != "outside_home" {
		t.Fatalf("read through copied link: %v", err)
	}
	if err := e.client.Copy(ctx, "uxsalice", "/steal/x", "/copied2"); code(err) == "" {
		t.Fatal("copy through a link that leaves the home succeeded")
	}
	// through '..'
	if _, err := e.client.List(ctx, "uxsalice", "/../bob"); code(err) != "not_found" {
		t.Fatalf("dot-dot: %v", err)
	}
	if fi, err := os.Lstat(filepath.Join(e.alice, "copied")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the copy is not a link: bob's content was read")
	}

	// bob still sees his own file
	txt, err := e.client.ReadText(ctx, "uxsbob", "/secret.txt")
	if err != nil || txt.Content != "bob only" {
		t.Fatalf("bob: %+v %v", txt, err)
	}
}

func TestHandshakeIsEnforced(t *testing.T) {
	e := start(t)
	ctx := context.Background()

	wrong := fsclient.New(e.socket, []byte("wrong-key-wrong-key-wrong-key-123"))
	if _, err := wrong.List(ctx, "uxsalice", "/"); !errors.Is(err, httpx.ErrUnavailable) && code(err) != "unavailable" {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := e.client.List(ctx, "uxsmallory", "/"); code(err) != "unavailable" {
		t.Fatalf("unknown user: %v", err)
	}

	// a raw connection that never sends a frame is dropped
	conn, err := net.Dial("unix", e.socket)
	must(t, err)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("silent connection got an answer")
	}
}
