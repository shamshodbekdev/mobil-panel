//go:build linux

package fsroot

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// ArchiveLimits bound packing and unpacking.
type ArchiveLimits struct {
	MaxBytes   int64 // total uncompressed bytes
	MaxEntries int
	MaxRatio   int64 // uncompressed/compressed per zip entry (zip bombs)
}

// ErrUnsupported is returned for archive formats other than zip, tar, tar.gz.
var ErrUnsupported = errors.New("unsupported archive format")

// ---------------------------------------------------------------- packing ---

// Zip packs the given entries (relative to the root) into a new zip file at dest.
// Symlinks are not followed and not stored.
func (r *Root) Zip(srcs []string, dest string, lim ArchiveLimits) error {
	if len(srcs) == 0 {
		return ErrInvalidPath
	}
	for _, s := range srcs {
		if s == "" || s == dest {
			return ErrInvalidPath
		}
	}
	dfd, dname, err := r.parent(dest)
	if err != nil {
		return err
	}
	defer unix.Close(dfd)

	tmp := tempName(dname)
	fd, err := unix.Openat(dfd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o644)
	if err != nil {
		return mapErr(err)
	}
	f := os.NewFile(uintptr(fd), tmp)
	zw := zip.NewWriter(f)
	b := &budget{bytes: lim.MaxBytes, entries: lim.MaxEntries}

	err = func() error {
		for _, s := range srcs {
			pfd, name, err := r.parent(s)
			if err != nil {
				return err
			}
			err = zipAt(zw, pfd, name, name, b, 0)
			unix.Close(pfd)
			if err != nil {
				return err
			}
		}
		if err := zw.Close(); err != nil {
			return err
		}
		return f.Sync()
	}()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = unix.Renameat2(dfd, tmp, dfd, dname, unix.RENAME_NOREPLACE)
	}
	if err != nil {
		_ = unix.Unlinkat(dfd, tmp, 0)
		return mapErr(err)
	}
	return nil
}

func zipAt(zw *zip.Writer, dfd int, name, archivePath string, b *budget, depth int) error {
	if depth > 128 {
		return ErrTooLarge
	}
	var st unix.Stat_t
	if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return mapErr(err)
	}
	mod := time.Unix(st.Mtim.Sec, 0)
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFREG:
		if err := b.take(1, st.Size); err != nil {
			return err
		}
		h := &zip.FileHeader{Name: archivePath, Method: zip.Deflate, Modified: mod}
		h.SetMode(os.FileMode(st.Mode & 0o777))
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		fd, err := unix.Openat(dfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return mapErr(err)
		}
		src := os.NewFile(uintptr(fd), name)
		_, err = io.Copy(w, io.LimitReader(src, st.Size))
		src.Close()
		return mapErr(err)

	case unix.S_IFDIR:
		if err := b.take(1, 0); err != nil {
			return err
		}
		h := &zip.FileHeader{Name: archivePath + "/", Modified: mod}
		h.SetMode(os.ModeDir | os.FileMode(st.Mode&0o777))
		if _, err := zw.CreateHeader(h); err != nil {
			return err
		}
		fd, err := unix.Openat(dfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return mapErr(err)
		}
		dir := os.NewFile(uintptr(fd), name)
		defer dir.Close()
		for {
			names, rerr := dir.Readdirnames(256)
			for _, child := range names {
				if err := zipAt(zw, fd, child, archivePath+"/"+child, b, depth+1); err != nil {
					return err
				}
			}
			if rerr != nil || len(names) == 0 {
				return nil
			}
		}
	}
	return nil // symlinks and special files are left out
}

// -------------------------------------------------------------- unpacking ---

// entryPath turns an archive member name into a path relative to the
// destination, refusing anything absolute or climbing out with "..".
func entryPath(name string) (string, bool) {
	name = strings.ReplaceAll(name, "\\", "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsRune(name, 0) ||
		(len(name) > 1 && name[1] == ':') { // C:/...
		return "", false
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	for _, part := range strings.Split(clean, "/") {
		if len(part) > maxNameLen {
			return "", false
		}
	}
	return clean, true
}

// Extract unpacks archive (zip, tar, tar.gz) into directory dest, creating it when
// missing. Existing files are replaced only when overwrite is set. Links, devices and
// any member that would land outside dest are skipped; unpacking stops at the limits.
func (r *Root) Extract(archive, dest string, overwrite bool, lim ArchiveLimits) (int, error) {
	f, err := r.OpenFile(archive)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if err := r.Mkdir(dest, true); err != nil && !errors.Is(err, ErrExists) {
		return 0, err
	}
	if dest != "" {
		if e, err := r.Stat(dest); err != nil || e.Type != "dir" {
			return 0, ErrNotDir
		}
	}

	x := &extractor{r: r, dest: dest, overwrite: overwrite, b: &budget{bytes: lim.MaxBytes, entries: lim.MaxEntries}, ratio: lim.MaxRatio}
	lower := strings.ToLower(archive)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		st, err := f.Stat()
		if err != nil {
			return 0, err
		}
		zr, err := zip.NewReader(f, st.Size())
		if err != nil {
			return 0, ErrUnsupported
		}
		err = x.zip(zr)
		return x.count, err
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		gz, err := gzip.NewReader(f)
		if err != nil {
			return 0, ErrUnsupported
		}
		defer gz.Close()
		err = x.tar(tar.NewReader(gz))
		return x.count, err
	case strings.HasSuffix(lower, ".tar"):
		err = x.tar(tar.NewReader(f))
		return x.count, err
	}
	return 0, ErrUnsupported
}

type extractor struct {
	r         *Root
	dest      string
	overwrite bool
	b         *budget
	ratio     int64
	count     int
}

func (x *extractor) target(rel string) string {
	if x.dest == "" {
		return rel
	}
	return x.dest + "/" + rel
}

func (x *extractor) dir(rel string) error {
	if err := x.b.take(1, 0); err != nil {
		return err
	}
	err := x.r.Mkdir(x.target(rel), true)
	if errors.Is(err, ErrExists) {
		return nil
	}
	return err
}

func (x *extractor) file(rel string, mode os.FileMode, src io.Reader, declared int64) error {
	if err := x.b.take(1, 0); err != nil {
		return err
	}
	t := x.target(rel)
	if dir, _ := split(t); dir != "" && dir != x.dest {
		if err := x.r.Mkdir(dir, true); err != nil && !errors.Is(err, ErrExists) {
			return err
		}
	}
	flags := unix.O_WRONLY | unix.O_CREAT | unix.O_NOFOLLOW
	if x.overwrite {
		flags |= unix.O_TRUNC
	} else {
		flags |= unix.O_EXCL
	}
	// group/world write and special bits are dropped; the owner's execute bit is kept
	perm := uint32(mode.Perm()&0o755) | 0o600
	fd, err := x.r.openat(t, flags, perm)
	if errors.Is(err, ErrExists) && !x.overwrite {
		return nil // keep the existing file
	}
	if err != nil {
		return err
	}
	out := os.NewFile(uintptr(fd), t)
	lr := &limitedReader{r: src, left: x.b.bytes}
	n, err := io.Copy(out, lr)
	x.b.bytes -= n
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if pfd, name, perr := x.r.parent(t); perr == nil { // no partial file left behind
			_ = unix.Unlinkat(pfd, name, 0)
			unix.Close(pfd)
		}
		return mapErr(err)
	}
	x.count++
	return nil
}

func (x *extractor) zip(zr *zip.Reader) error {
	if len(zr.File) > x.b.entries {
		return ErrTooLarge
	}
	for _, zf := range zr.File {
		rel, ok := entryPath(zf.Name)
		if !ok {
			continue
		}
		mode := zf.Mode()
		switch {
		case mode.IsDir():
			if err := x.dir(rel); err != nil {
				return err
			}
		case mode.IsRegular():
			if x.ratio > 0 && zf.CompressedSize64 > 0 && zf.UncompressedSize64/zf.CompressedSize64 > uint64(x.ratio) {
				return ErrTooLarge
			}
			rc, err := zf.Open()
			if err != nil {
				return ErrUnsupported
			}
			err = x.file(rel, mode, rc, int64(zf.UncompressedSize64))
			rc.Close()
			if err != nil {
				return err
			}
		}
		// symlinks and special files: skipped
	}
	return nil
}

func (x *extractor) tar(tr *tar.Reader) error {
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrUnsupported
		}
		rel, ok := entryPath(h.Name)
		if !ok {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := x.dir(rel); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := x.file(rel, os.FileMode(h.Mode), tr, h.Size); err != nil {
				return err
			}
		}
	}
}
