//go:build linux

package fsroot

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setup builds:
//
//	outside/secret.txt          (must never be reachable)
//	home/www/index.php
//	home/logs/                  (protected)
//	home/escape -> ../outside   (relative link leaving the root)
//	home/abs -> /etc            (absolute link)
//	home/inner -> www           (link inside the root: allowed)
func setup(t *testing.T) (*Root, string, string) {
	t.Helper()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{outside, filepath.Join(home, "www"), filepath.Join(home, "logs")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("TOP SECRET"), 0o600))
	must(t, os.WriteFile(filepath.Join(home, "www", "index.php"), []byte("<?php echo 1;"), 0o644))
	must(t, os.Symlink("../outside", filepath.Join(home, "escape")))
	must(t, os.Symlink("/etc", filepath.Join(home, "abs")))
	must(t, os.Symlink("www", filepath.Join(home, "inner")))

	r, err := Open(home, []string{"logs", "www"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, home, outside
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCleanKeepsPathsInsideTheRoot(t *testing.T) {
	cases := map[string]string{
		"":                  "",
		"/":                 "",
		"/www/../www/a.php": "www/a.php",
		"../../etc/passwd":  "etc/passwd", // ".." at the top stays at the top
		"www//x/":           "www/x",
	}
	for in, want := range cases {
		got, err := Clean(in)
		if err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"a\x00b", strings.Repeat("a", 5000), "/" + strings.Repeat("b", 300)} {
		if _, err := Clean(bad); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Clean(%q...) accepted", bad[:min(len(bad), 10)])
		}
	}
}

func TestSymlinksCannotLeaveTheRoot(t *testing.T) {
	r, _, outside := setup(t)

	for _, p := range []string{"escape/secret.txt", "abs/passwd", "escape"} {
		if f, err := r.OpenFile(p); err == nil {
			f.Close()
			t.Errorf("OpenFile(%q) escaped", p)
		}
		if _, _, err := r.List(p, 10); err == nil {
			t.Errorf("List(%q) escaped", p)
		}
		if _, err := r.WriteFile(p+"/new.txt", strings.NewReader("x"), 10, true); err == nil {
			t.Errorf("WriteFile through %q escaped", p)
		}
		if err := r.Mkdir(p+"/d", false); err == nil {
			t.Errorf("Mkdir through %q escaped", p)
		}
	}
	if err := r.Copy("escape/secret.txt", "stolen.txt", CopyLimits{MaxBytes: 1 << 20, MaxEntries: 10}); err == nil {
		t.Error("Copy read through an escaping link")
	}
	if err := r.Rename("www/index.php", "escape/moved.php"); err == nil {
		t.Error("Rename moved a file outside")
	}

	// nothing outside changed
	entries, _ := os.ReadDir(outside)
	if len(entries) != 1 {
		t.Fatalf("outside directory changed: %v", entries)
	}

	// a link that stays inside works
	f, err := r.OpenFile("inner/index.php")
	if err != nil {
		t.Fatalf("inner link: %v", err)
	}
	f.Close()
}

func TestRemoveDeletesTheLinkNotItsTarget(t *testing.T) {
	r, _, outside := setup(t)
	if err := r.Remove("escape"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Fatal("the link's target was deleted")
	}
}

func TestProtectedEntries(t *testing.T) {
	r, _, _ := setup(t)
	for _, p := range []string{"", "logs", "www"} {
		if err := r.Remove(p); !errors.Is(err, ErrProtected) {
			t.Errorf("Remove(%q) = %v", p, err)
		}
	}
	if err := r.Rename("logs", "old-logs"); !errors.Is(err, ErrProtected) {
		t.Errorf("Rename(logs) = %v", err)
	}
	// content inside a protected directory is the customer's
	if err := r.Remove("www/index.php"); err != nil {
		t.Errorf("Remove inside www: %v", err)
	}
}

func TestWriteFileIsAtomicAndBounded(t *testing.T) {
	r, home, _ := setup(t)

	n, err := r.WriteFile("www/new.txt", strings.NewReader("hello"), 100, false)
	if err != nil || n != 5 {
		t.Fatalf("write: %d %v", n, err)
	}
	if _, err := r.WriteFile("www/new.txt", strings.NewReader("x"), 100, false); !errors.Is(err, ErrExists) {
		t.Fatalf("overwrite without consent: %v", err)
	}
	if _, err := r.WriteFile("www/new.txt", strings.NewReader("bye"), 100, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "www", "new.txt")); string(b) != "bye" {
		t.Fatalf("content = %q", b)
	}

	if _, err := r.WriteFile("www/big.bin", bytes.NewReader(make([]byte, 101)), 100, false); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit: %v", err)
	}
	// no partial or temporary file left
	entries, _ := os.ReadDir(filepath.Join(home, "www"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".~") || e.Name() == "big.bin" {
			t.Errorf("left behind: %s", e.Name())
		}
	}

	if _, err := r.WriteFile("inner", strings.NewReader("x"), 10, true); err == nil {
		t.Error("replaced a symlink with a file")
	}
}

func TestRenameCopyChmod(t *testing.T) {
	r, home, _ := setup(t)
	must(t, r.Mkdir("www/a/b", true))
	_, err := r.WriteFile("www/a/b/f.txt", strings.NewReader("data"), 100, false)
	must(t, err)

	if err := r.Copy("www/a", "www/a/b/inside", CopyLimits{MaxBytes: 1 << 20, MaxEntries: 100}); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("copy into itself: %v", err)
	}
	if err := r.Copy("www/a", "www/a2", CopyLimits{MaxBytes: 1 << 20, MaxEntries: 100}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "www/a2/b/f.txt")); string(b) != "data" {
		t.Fatalf("copy content = %q", b)
	}
	if err := r.Copy("www/a", "www/a3", CopyLimits{MaxBytes: 2, MaxEntries: 100}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("copy limit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "www/a3")); !os.IsNotExist(err) {
		t.Error("partial copy left behind")
	}

	if err := r.Rename("www/a2", "www/a"); !errors.Is(err, ErrExists) {
		t.Errorf("rename over existing: %v", err)
	}
	must(t, r.Rename("www/a2", "www/renamed"))

	must(t, r.Chmod("www/renamed/b/f.txt", 0o600))
	if e, _ := r.Stat("www/renamed/b/f.txt"); e.Mode != "0600" {
		t.Errorf("mode = %s", e.Mode)
	}
	if err := r.Chmod("www/renamed/b/f.txt", 0o4755); err == nil {
		t.Error("setuid bit accepted")
	}
	if err := r.Chmod("inner", 0o777); err == nil {
		t.Error("chmod through a symlink accepted")
	}
}

func TestListAndStat(t *testing.T) {
	r, _, _ := setup(t)
	entries, truncated, err := r.List("", 100)
	if err != nil || truncated {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, e := range entries {
		types[e.Name] = e.Type
	}
	if types["www"] != "dir" || types["escape"] != "link" || types["inner"] != "link" {
		t.Fatalf("types = %v", types)
	}
	if _, truncated, _ := r.List("", 2); !truncated {
		t.Error("limit not applied")
	}
	if e, err := r.Stat("escape"); err != nil || e.Target != "../outside" {
		t.Errorf("stat link: %+v %v", e, err)
	}
	if _, err := r.Stat("www/nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stat missing: %v", err)
	}
}

// ------------------------------------------------------------------ archives ---

type member struct {
	name, body string
	link       string
}

func makeZip(t *testing.T, members []member) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, m := range members {
		h := &zip.FileHeader{Name: m.name, Method: zip.Deflate}
		if m.link != "" {
			h.SetMode(os.ModeSymlink | 0o777)
		} else {
			h.SetMode(0o4755) // setuid must be dropped on extract
		}
		w, err := zw.CreateHeader(h)
		must(t, err)
		if m.link != "" {
			io.WriteString(w, m.link)
		} else {
			io.WriteString(w, m.body)
		}
	}
	must(t, zw.Close())
	return buf.Bytes()
}

func TestExtractZipStaysInsideTheDestination(t *testing.T) {
	r, home, outside := setup(t)
	data := makeZip(t, []member{
		{name: "site/index.html", body: "ok"},
		{name: "../../outside/pwned.txt", body: "x"},
		{name: "/etc/cron.d/evil", body: "x"},
		{name: "C:/windows/evil", body: "x"},
		{name: "site/link", link: "/etc/passwd"},
		{name: "site/link/through.txt", body: "x"},
	})
	_, err := r.WriteFile("upload.zip", bytes.NewReader(data), 1<<20, false)
	must(t, err)

	n, err := r.Extract("upload.zip", "www/new", false, ArchiveLimits{MaxBytes: 1 << 20, MaxEntries: 100, MaxRatio: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "www/new/site/index.html")); string(b) != "ok" {
		t.Fatalf("regular member: %q", b)
	}
	if st, _ := os.Stat(filepath.Join(home, "www/new/site/index.html")); st.Mode()&os.ModeSetuid != 0 {
		t.Error("setuid kept")
	}
	if _, err := os.Lstat(filepath.Join(home, "www/new/site/link")); err == nil {
		if st, _ := os.Lstat(filepath.Join(home, "www/new/site/link")); st.Mode()&os.ModeSymlink != 0 {
			t.Error("symlink member extracted")
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Fatal("archive wrote outside the root")
	}
	if n < 1 {
		t.Fatalf("count = %d", n)
	}
}

func TestExtractStopsZipBombs(t *testing.T) {
	r, home, _ := setup(t)
	data := makeZip(t, []member{{name: "zeros.bin", body: strings.Repeat("\x00", 1<<20)}})
	_, err := r.WriteFile("bomb.zip", bytes.NewReader(data), 1<<20, false)
	must(t, err)

	if _, err := r.Extract("bomb.zip", "www/b1", false, ArchiveLimits{MaxBytes: 10 << 20, MaxEntries: 10, MaxRatio: 100}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("ratio: %v", err)
	}
	if _, err := r.Extract("bomb.zip", "www/b2", false, ArchiveLimits{MaxBytes: 1000, MaxEntries: 10, MaxRatio: 0}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("size: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "www/b2/zeros.bin")); !os.IsNotExist(err) {
		t.Error("partial member left behind")
	}
}

func TestExtractTarGzAndRoundTripZip(t *testing.T) {
	r, home, _ := setup(t)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(h *tar.Header, body string) {
		h.Size = int64(len(body))
		must(t, tw.WriteHeader(h))
		io.WriteString(tw, body)
	}
	add(&tar.Header{Name: "app/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	add(&tar.Header{Name: "app/main.py", Typeflag: tar.TypeReg, Mode: 0o644}, "print(1)")
	add(&tar.Header{Name: "app/evil", Typeflag: tar.TypeSymlink, Linkname: "/etc/shadow"}, "")
	add(&tar.Header{Name: "../escape.txt", Typeflag: tar.TypeReg, Mode: 0o644}, "x")
	must(t, tw.Close())
	must(t, gz.Close())
	_, err := r.WriteFile("app.tar.gz", &buf, 1<<20, false)
	must(t, err)

	if _, err := r.Extract("app.tar.gz", "", false, ArchiveLimits{MaxBytes: 1 << 20, MaxEntries: 10}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "app/main.py")); string(b) != "print(1)" {
		t.Fatalf("tar member: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(home, "app/evil")); err == nil {
		t.Error("tar symlink extracted")
	}

	must(t, r.Zip([]string{"app", "www"}, "backup.zip", ArchiveLimits{MaxBytes: 1 << 20, MaxEntries: 100}))
	zr, err := zip.OpenReader(filepath.Join(home, "backup.zip"))
	must(t, err)
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["app/main.py"] || !names["www/index.php"] {
		t.Fatalf("zip members = %v", names)
	}
	if err := r.Zip([]string{"app"}, "backup.zip", ArchiveLimits{MaxBytes: 1 << 20, MaxEntries: 100}); err == nil {
		t.Error("existing archive overwritten")
	}

	if _, err := r.Extract("www/index.php", "x", false, ArchiveLimits{MaxBytes: 1, MaxEntries: 1}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("non-archive: %v", err)
	}
}
