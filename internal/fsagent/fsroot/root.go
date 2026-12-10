//go:build linux

// Package fsroot performs file operations confined to one directory tree.
//
// Every path is resolved by the kernel with openat2(RESOLVE_BENEATH |
// RESOLVE_NO_MAGICLINKS) relative to a directory descriptor opened once: "..",
// absolute symlinks and symlinks pointing outside the tree fail with EXDEV instead
// of escaping, and there is no window between checking a path and using it. The
// package never resolves paths with string manipulation alone.
//
// It is meant to run in a process that already dropped privileges to the owner of
// the tree (see package fsagent); confinement and Unix permissions then both apply.
package fsroot

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Errors returned for invalid requests (the HTTP layer maps them to 4xx).
var (
	ErrInvalidPath = errors.New("invalid path")
	ErrOutside     = errors.New("path leaves the home directory")
	ErrProtected   = errors.New("this item is managed by the control panel")
	ErrExists      = errors.New("already exists")
	ErrNotFound    = errors.New("not found")
	ErrNotDir      = errors.New("not a directory")
	ErrIsDir       = errors.New("is a directory")
	ErrTooLarge    = errors.New("limit exceeded")
)

const (
	maxPathLen = 4096
	maxNameLen = 255
	resolve    = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_MAGICLINKS
)

// Root is an open directory tree.
type Root struct {
	fd        int
	path      string
	protected map[string]bool // top-level names that cannot be removed or renamed
}

// Open opens dir as the root of all later operations.
func Open(dir string, protected []string) (*Root, error) {
	fd, err := unix.Open(dir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open root %s: %w", dir, err)
	}
	p := make(map[string]bool, len(protected))
	for _, name := range protected {
		p[name] = true
	}
	return &Root{fd: fd, path: dir, protected: p}, nil
}

// Close releases the root descriptor.
func (r *Root) Close() error { return unix.Close(r.fd) }

// Clean validates a client path ("/www/site/index.php", "www/site", "") and returns
// it relative to the root without leading or trailing slashes ("" = the root).
func Clean(p string) (string, error) {
	if len(p) > maxPathLen || strings.ContainsRune(p, 0) {
		return "", ErrInvalidPath
	}
	c := strings.TrimPrefix(path.Clean("/"+p), "/")
	// path.Clean("/..") is "/": a request for ".." stays at the root instead of leaving it
	for _, part := range strings.Split(c, "/") {
		if len(part) > maxNameLen {
			return "", ErrInvalidPath
		}
	}
	return c, nil
}

func split(rel string) (dir, name string) {
	i := strings.LastIndexByte(rel, '/')
	if i < 0 {
		return "", rel
	}
	return rel[:i], rel[i+1:]
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EXDEV), errors.Is(err, unix.ELOOP):
		return ErrOutside
	case errors.Is(err, unix.ENOENT):
		return ErrNotFound
	case errors.Is(err, unix.EEXIST), errors.Is(err, unix.ENOTEMPTY):
		return ErrExists
	case errors.Is(err, unix.ENOTDIR):
		return ErrNotDir
	case errors.Is(err, unix.EISDIR):
		return ErrIsDir
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return fs.ErrPermission
	case errors.Is(err, unix.EDQUOT), errors.Is(err, unix.ENOSPC):
		return ErrQuota
	case errors.Is(err, unix.ENAMETOOLONG):
		return ErrInvalidPath
	}
	return err
}

// ErrQuota means the account ran out of disk space.
var ErrQuota = errors.New("disk quota exceeded")

func (r *Root) openat(rel string, flags int, mode uint32) (int, error) {
	if rel == "" {
		rel = "."
	}
	fd, err := unix.Openat2(r.fd, rel, &unix.OpenHow{
		Flags:   uint64(flags | unix.O_CLOEXEC),
		Mode:    uint64(mode),
		Resolve: resolve,
	})
	for errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) { // a concurrent rename: retry
		fd, err = unix.Openat2(r.fd, rel, &unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Mode: uint64(mode), Resolve: resolve})
	}
	return fd, mapErr(err)
}

// parent opens the directory holding rel and returns it with the final name.
// The final component itself is never followed: operations act on the entry
// (a symlink is renamed or deleted, not its target).
func (r *Root) parent(rel string) (int, string, error) {
	if rel == "" {
		return -1, "", ErrInvalidPath
	}
	dir, name := split(rel)
	if name == "." || name == ".." || name == "" {
		return -1, "", ErrInvalidPath
	}
	fd, err := r.openat(dir, unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		return -1, "", err
	}
	return fd, name, nil
}

func (r *Root) guard(rel string) error {
	if rel == "" {
		return ErrProtected
	}
	if !strings.Contains(rel, "/") && r.protected[rel] {
		return ErrProtected
	}
	return nil
}

// Entry describes one directory entry.
type Entry struct {
	Name     string    `json:"name"`
	Type     string    `json:"type"` // file, dir, link, other
	Size     int64     `json:"size"`
	Mode     string    `json:"mode"` // octal permission bits, "0644"
	Modified time.Time `json:"modified"`
	Target   string    `json:"target,omitempty"` // symlink text
}

func typeOf(m uint32) string {
	switch m & unix.S_IFMT {
	case unix.S_IFREG:
		return "file"
	case unix.S_IFDIR:
		return "dir"
	case unix.S_IFLNK:
		return "link"
	}
	return "other"
}

func entryFromStat(name string, st *unix.Stat_t) Entry {
	return Entry{
		Name:     name,
		Type:     typeOf(st.Mode),
		Size:     st.Size,
		Mode:     fmt.Sprintf("%04o", st.Mode&0o7777),
		Modified: time.Unix(st.Mtim.Sec, st.Mtim.Nsec).UTC(),
	}
}

// Stat describes rel without following a final symlink.
func (r *Root) Stat(rel string) (Entry, error) {
	if rel == "" {
		var st unix.Stat_t
		if err := unix.Fstat(r.fd, &st); err != nil {
			return Entry{}, mapErr(err)
		}
		return entryFromStat("", &st), nil
	}
	dfd, name, err := r.parent(rel)
	if err != nil {
		return Entry{}, err
	}
	defer unix.Close(dfd)
	return statAt(dfd, name)
}

func statAt(dfd int, name string) (Entry, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return Entry{}, mapErr(err)
	}
	e := entryFromStat(name, &st)
	if e.Type == "link" {
		buf := make([]byte, 4096)
		if n, err := unix.Readlinkat(dfd, name, buf); err == nil {
			e.Target = string(buf[:n])
		}
	}
	return e, nil
}

// List returns the entries of directory rel, at most limit of them.
func (r *Root) List(rel string, limit int) ([]Entry, bool, error) {
	fd, err := r.openat(rel, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, false, err
	}
	f := os.NewFile(uintptr(fd), rel)
	defer f.Close()

	names, err := f.Readdirnames(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, mapErr(err)
	}
	truncated := len(names) > limit
	if truncated {
		names = names[:limit]
	}
	out := make([]Entry, 0, len(names))
	for _, name := range names {
		e, err := statAt(fd, name)
		if err != nil {
			continue // removed while listing
		}
		out = append(out, e)
	}
	return out, truncated, nil
}

// OpenFile opens a regular file for reading (symlinks inside the tree are followed).
func (r *Root) OpenFile(rel string) (*os.File, error) {
	fd, err := r.openat(rel, unix.O_RDONLY|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return nil, mapErr(err)
	}
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		unix.Close(fd)
		return nil, ErrIsDir
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG { // no FIFOs or devices: they could block forever
		unix.Close(fd)
		return nil, ErrInvalidPath
	}
	// back to blocking reads
	if err := unix.SetNonblock(fd, false); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), rel), nil
}

// Mkdir creates directory rel (and its missing parents when parents is true).
func (r *Root) Mkdir(rel string, parents bool) error {
	if rel == "" {
		return ErrExists
	}
	if parents {
		parts := strings.Split(rel, "/")
		for i := 1; i < len(parts); i++ {
			if err := r.Mkdir(strings.Join(parts[:i], "/"), false); err != nil && !errors.Is(err, ErrExists) {
				return err
			}
		}
	}
	dfd, name, err := r.parent(rel)
	if err != nil {
		return err
	}
	defer unix.Close(dfd)
	return mapErr(unix.Mkdirat(dfd, name, 0o755))
}

// Rename moves from to to; an existing destination is never replaced.
func (r *Root) Rename(from, to string) error {
	if err := r.guard(from); err != nil {
		return err
	}
	if to == "" {
		return ErrExists
	}
	if to == from || strings.HasPrefix(to+"/", from+"/") {
		return ErrInvalidPath // into itself
	}
	sfd, sname, err := r.parent(from)
	if err != nil {
		return err
	}
	defer unix.Close(sfd)
	dfd, dname, err := r.parent(to)
	if err != nil {
		return err
	}
	defer unix.Close(dfd)
	return mapErr(unix.Renameat2(sfd, sname, dfd, dname, unix.RENAME_NOREPLACE))
}

// Chmod sets permission bits; setuid, setgid and sticky bits are never set.
func (r *Root) Chmod(rel string, mode uint32) error {
	if mode > 0o777 {
		return ErrInvalidPath
	}
	if rel == "" {
		return ErrProtected
	}
	dfd, name, err := r.parent(rel)
	if err != nil {
		return err
	}
	defer unix.Close(dfd)
	var st unix.Stat_t
	if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return mapErr(err)
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return ErrInvalidPath // permissions of a link are meaningless and would hit its target
	}
	return mapErr(unix.Fchmodat(dfd, name, mode, 0))
}

// Remove deletes rel; directories are removed recursively.
func (r *Root) Remove(rel string) error {
	if err := r.guard(rel); err != nil {
		return err
	}
	dfd, name, err := r.parent(rel)
	if err != nil {
		return err
	}
	defer unix.Close(dfd)
	return removeAt(dfd, name, 0)
}

func removeAt(dfd int, name string, depth int) error {
	if depth > 256 {
		return ErrTooLarge
	}
	err := unix.Unlinkat(dfd, name, 0)
	if err == nil || errors.Is(err, unix.ENOENT) {
		return nil
	}
	if !errors.Is(err, unix.EISDIR) && !errors.Is(err, unix.EPERM) {
		return mapErr(err)
	}
	// a directory: open it without following symlinks and empty it first
	fd, err := unix.Openat(dfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return mapErr(err)
	}
	f := os.NewFile(uintptr(fd), name)
	for {
		names, rerr := f.Readdirnames(512)
		for _, child := range names {
			if err := removeAt(fd, child, depth+1); err != nil {
				f.Close()
				return err
			}
		}
		if rerr != nil || len(names) == 0 {
			break
		}
	}
	f.Close()
	return mapErr(unix.Unlinkat(dfd, name, unix.AT_REMOVEDIR))
}
