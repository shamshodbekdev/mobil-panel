//go:build linux

package fsroot

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func tempName(name string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	n := ".~" + hex.EncodeToString(b[:]) + "." + name
	if len(n) > maxNameLen {
		n = n[:maxNameLen]
	}
	return n
}

// limitedReader fails instead of silently truncating at the limit.
type limitedReader struct {
	r    io.Reader
	left int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.left <= 0 {
		var one [1]byte
		if n, _ := l.r.Read(one[:]); n > 0 {
			return 0, ErrTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}

// WriteFile stores src at rel, at most max bytes. The data goes to a temporary
// file in the same directory that replaces the destination only once complete,
// so a dropped upload never leaves a half-written file behind.
func (r *Root) WriteFile(rel string, src io.Reader, max int64, overwrite bool) (int64, error) {
	if err := r.guard(rel); err != nil {
		return 0, err
	}
	dfd, name, err := r.parent(rel)
	if err != nil {
		return 0, err
	}
	defer unix.Close(dfd)

	var st unix.Stat_t
	exists := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil
	if exists && !overwrite {
		return 0, ErrExists
	}
	mode := uint32(0o644)
	if exists {
		if st.Mode&unix.S_IFMT != unix.S_IFREG {
			return 0, ErrIsDir // never replace a directory or a symlink with a file
		}
		mode = st.Mode & 0o777
	}

	tmp := tempName(name)
	fd, err := unix.Openat(dfd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
	if err != nil {
		return 0, mapErr(err)
	}
	f := os.NewFile(uintptr(fd), tmp)
	n, err := io.Copy(f, &limitedReader{r: src, left: max})
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = unix.Fchmodat(dfd, tmp, mode, 0) // umask-independent
	}
	if err == nil {
		flags := uint(unix.RENAME_NOREPLACE)
		if overwrite {
			flags = 0
		}
		err = unix.Renameat2(dfd, tmp, dfd, name, flags)
	}
	if err != nil {
		_ = unix.Unlinkat(dfd, tmp, 0)
		if errors.Is(err, ErrTooLarge) {
			return n, ErrTooLarge
		}
		return n, mapErr(err)
	}
	return n, nil
}

// CopyLimits bound a recursive copy.
type CopyLimits struct {
	MaxBytes   int64
	MaxEntries int
}

type budget struct {
	bytes   int64
	entries int
}

func (b *budget) take(entries int, bytes int64) error {
	b.entries -= entries
	b.bytes -= bytes
	if b.entries < 0 || b.bytes < 0 {
		return ErrTooLarge
	}
	return nil
}

// Copy duplicates from (a file, link or directory tree) at to. Nothing is overwritten.
func (r *Root) Copy(from, to string, lim CopyLimits) error {
	if from == "" || to == "" {
		return ErrInvalidPath
	}
	if to == from || strings.HasPrefix(to+"/", from+"/") {
		return ErrInvalidPath // into itself: would never end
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
	b := &budget{bytes: lim.MaxBytes, entries: lim.MaxEntries}
	if err := copyAt(sfd, sname, dfd, dname, b, 0); err != nil {
		if !errors.Is(err, ErrExists) {
			_ = removeAt(dfd, dname, 0) // do not leave a partial copy
		}
		return err
	}
	return nil
}

func copyAt(sfd int, sname string, dfd int, dname string, b *budget, depth int) error {
	if depth > 128 {
		return ErrTooLarge
	}
	var st unix.Stat_t
	if err := unix.Fstatat(sfd, sname, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return mapErr(err)
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFLNK:
		if err := b.take(1, 0); err != nil {
			return err
		}
		buf := make([]byte, 4096)
		n, err := unix.Readlinkat(sfd, sname, buf)
		if err != nil {
			return mapErr(err)
		}
		return mapErr(unix.Symlinkat(string(buf[:n]), dfd, dname))

	case unix.S_IFREG:
		if err := b.take(1, st.Size); err != nil {
			return err
		}
		in, err := unix.Openat(sfd, sname, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return mapErr(err)
		}
		src := os.NewFile(uintptr(in), sname)
		defer src.Close()
		out, err := unix.Openat(dfd, dname, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, st.Mode&0o777)
		if err != nil {
			return mapErr(err)
		}
		dst := os.NewFile(uintptr(out), dname)
		_, err = io.Copy(dst, io.LimitReader(src, st.Size+1))
		if cerr := dst.Close(); err == nil {
			err = cerr
		}
		return mapErr(err)

	case unix.S_IFDIR:
		if err := b.take(1, 0); err != nil {
			return err
		}
		if err := unix.Mkdirat(dfd, dname, st.Mode&0o777|0o700); err != nil {
			return mapErr(err)
		}
		in, err := unix.Openat(sfd, sname, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return mapErr(err)
		}
		dir := os.NewFile(uintptr(in), sname)
		defer dir.Close()
		out, err := unix.Openat(dfd, dname, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return mapErr(err)
		}
		defer unix.Close(out)
		for {
			names, rerr := dir.Readdirnames(256)
			for _, name := range names {
				if err := copyAt(in, name, out, name, b, depth+1); err != nil {
					return err
				}
			}
			if rerr != nil || len(names) == 0 {
				break
			}
		}
		return mapErr(unix.Fchmodat(dfd, dname, st.Mode&0o777, 0))
	}
	return nil // sockets, FIFOs, devices are skipped
}
