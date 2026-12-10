//go:build linux

// Package worker is the HTTP API served by an fsagent child process.
//
// The child already runs as the hosting user with no way back to root; every
// path is further confined to the user's home by package fsroot. The handler
// serves exactly one request per process.
package worker

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/fsroot"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// Limits bound what a single request may do.
type Limits struct {
	MaxUpload     int64 // bytes per uploaded file
	MaxEditable   int64 // bytes returned by /read?text=1
	MaxListing    int
	MaxCopyBytes  int64
	MaxEntries    int
	MaxRatio      int64
	MaxBatchPaths int
}

// DefaultLimits are used for zero fields.
var DefaultLimits = Limits{
	MaxUpload:     512 << 20,
	MaxEditable:   2 << 20,
	MaxListing:    5000,
	MaxCopyBytes:  4 << 30,
	MaxEntries:    100_000,
	MaxRatio:      200,
	MaxBatchPaths: 200,
}

// Handler serves the file API for one root.
type Handler struct {
	root *fsroot.Root
	lim  Limits
	log  *slog.Logger
	mux  *http.ServeMux
}

// New returns a Handler.
func New(root *fsroot.Root, lim Limits, log *slog.Logger) *Handler {
	h := &Handler{root: root, lim: lim, log: log, mux: http.NewServeMux()}
	a := func(fn httpx.Handler) http.HandlerFunc { return httpx.Adapt(log, fn) }
	h.mux.HandleFunc("GET /list", a(h.list))
	h.mux.HandleFunc("GET /stat", a(h.stat))
	h.mux.HandleFunc("GET /read", a(h.read))
	h.mux.HandleFunc("PUT /write", a(h.write))
	h.mux.HandleFunc("POST /mkdir", a(h.mkdir))
	h.mux.HandleFunc("POST /rename", a(h.rename))
	h.mux.HandleFunc("POST /copy", a(h.copy))
	h.mux.HandleFunc("POST /delete", a(h.remove))
	h.mux.HandleFunc("POST /chmod", a(h.chmod))
	h.mux.HandleFunc("POST /zip", a(h.zip))
	h.mux.HandleFunc("POST /extract", a(h.extract))
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// Error codes shared with the panel (it maps them to user-facing messages).
func fail(err error) error {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e
	}
	switch {
	case errors.Is(err, fsroot.ErrInvalidPath):
		return httpx.NewError(400, "invalid_path", "The path is not valid.")
	case errors.Is(err, fsroot.ErrOutside):
		return httpx.NewError(400, "outside_home", "The path leads outside your home directory.")
	case errors.Is(err, fsroot.ErrProtected):
		return httpx.NewError(403, "protected", "This item is managed by the control panel.")
	case errors.Is(err, fs.ErrPermission):
		return httpx.NewError(403, "permission_denied", "Permission denied.")
	case errors.Is(err, fsroot.ErrNotFound):
		return httpx.NewError(404, "not_found", "No such file or directory.")
	case errors.Is(err, fsroot.ErrExists):
		return httpx.NewError(409, "exists", "An item with this name already exists.")
	case errors.Is(err, fsroot.ErrNotDir):
		return httpx.NewError(409, "not_a_directory", "Not a directory.")
	case errors.Is(err, fsroot.ErrIsDir):
		return httpx.NewError(409, "is_a_directory", "This is a directory.")
	case errors.Is(err, fsroot.ErrTooLarge):
		return httpx.NewError(413, "too_large", "The size or item limit was exceeded.")
	case errors.Is(err, fsroot.ErrQuota):
		return httpx.NewError(507, "quota_exceeded", "Your disk quota is full.")
	case errors.Is(err, fsroot.ErrUnsupported):
		return httpx.NewError(415, "unsupported_archive", "Only zip, tar and tar.gz archives are supported.")
	}
	return err
}

func cleanParam(r *http.Request, name string) (string, error) {
	p, err := fsroot.Clean(r.URL.Query().Get(name))
	if err != nil {
		return "", fail(err)
	}
	return p, nil
}

func cleanAll(paths ...*string) error {
	for _, p := range paths {
		c, err := fsroot.Clean(*p)
		if err != nil {
			return fail(err)
		}
		*p = c
	}
	return nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	p, err := cleanParam(r, "path")
	if err != nil {
		return err
	}
	entries, truncated, err := h.root.List(p, h.lim.MaxListing)
	if err != nil {
		return fail(err)
	}
	httpx.JSON(w, 200, map[string]any{"path": "/" + p, "entries": entries, "truncated": truncated})
	return nil
}

func (h *Handler) stat(w http.ResponseWriter, r *http.Request) error {
	p, err := cleanParam(r, "path")
	if err != nil {
		return err
	}
	e, err := h.root.Stat(p)
	if err != nil {
		return fail(err)
	}
	httpx.JSON(w, 200, e)
	return nil
}

// read streams a file. With text=1 it refuses files too large to edit on a phone
// and binary files, so the editor never receives something it cannot show.
func (h *Handler) read(w http.ResponseWriter, r *http.Request) error {
	p, err := cleanParam(r, "path")
	if err != nil {
		return err
	}
	f, err := h.root.OpenFile(p)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}

	if r.URL.Query().Get("text") == "1" {
		if st.Size() > h.lim.MaxEditable {
			return httpx.NewError(413, "too_large_to_edit", "The file is too large to edit here; download it instead.")
		}
		b, err := io.ReadAll(io.LimitReader(f, h.lim.MaxEditable+1))
		if err != nil {
			return err
		}
		if !isText(b) {
			return httpx.NewError(415, "binary_file", "This is not a text file.")
		}
		httpx.JSON(w, 200, map[string]any{"path": "/" + p, "content": string(b), "size": len(b),
			"modified": st.ModTime().UTC()})
		return nil
	}

	name := path.Base("/" + p)
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, io.LimitReader(f, st.Size()))
	return nil
}

// isText accepts UTF-8 without NUL bytes.
func isText(b []byte) bool {
	if strings.ContainsRune(string(b), 0) {
		return false
	}
	return strings.ToValidUTF8(string(b), "�") == string(b)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request) error {
	p, err := cleanParam(r, "path")
	if err != nil {
		return err
	}
	if r.ContentLength > h.lim.MaxUpload {
		return fail(fsroot.ErrTooLarge)
	}
	n, err := h.root.WriteFile(p, r.Body, h.lim.MaxUpload, r.URL.Query().Get("overwrite") == "1")
	if err != nil {
		return fail(err)
	}
	httpx.JSON(w, 201, map[string]any{"path": "/" + p, "size": n})
	return nil
}

func (h *Handler) mkdir(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path    string `json:"path"`
		Parents bool   `json:"parents"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := cleanAll(&in.Path); err != nil {
		return err
	}
	if err := h.root.Mkdir(in.Path, in.Parents); err != nil {
		return fail(err)
	}
	httpx.JSON(w, 201, map[string]string{"path": "/" + in.Path})
	return nil
}

func (h *Handler) rename(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := cleanAll(&in.From, &in.To); err != nil {
		return err
	}
	if err := h.root.Rename(in.From, in.To); err != nil {
		return fail(err)
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) copy(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := cleanAll(&in.From, &in.To); err != nil {
		return err
	}
	if err := h.root.Copy(in.From, in.To, fsroot.CopyLimits{MaxBytes: h.lim.MaxCopyBytes, MaxEntries: h.lim.MaxEntries}); err != nil {
		return fail(err)
	}
	httpx.NoContent(w)
	return nil
}

// batchResult reports per-path outcomes so one failure does not hide the rest.
type batchResult struct {
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
}

func (h *Handler) paths(r *http.Request) ([]string, error) {
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Paths) == 0 || len(in.Paths) > h.lim.MaxBatchPaths {
		return nil, httpx.Validation(map[string]string{"paths": fmt.Sprintf("give 1 to %d paths", h.lim.MaxBatchPaths)})
	}
	for i := range in.Paths {
		if err := cleanAll(&in.Paths[i]); err != nil {
			return nil, err
		}
	}
	return in.Paths, nil
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) error {
	paths, err := h.paths(r)
	if err != nil {
		return err
	}
	out := make([]batchResult, 0, len(paths))
	var first error // when nothing could be deleted, the answer is the first reason
	for _, p := range paths {
		res := batchResult{Path: "/" + p}
		if err := h.root.Remove(p); err != nil {
			var e *httpx.Error
			if !errors.As(fail(err), &e) {
				h.log.Error("delete failed", slog.Any("error", err))
				e = httpx.ErrInternal
			}
			res.Error = e.Code
			if first == nil {
				first = e
			}
		}
		out = append(out, res)
	}
	if first != nil && !slices.ContainsFunc(out, func(r batchResult) bool { return r.Error == "" }) {
		return first
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"results": out})
	return nil
}

func (h *Handler) chmod(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := cleanAll(&in.Path); err != nil {
		return err
	}
	mode, err := strconv.ParseUint(in.Mode, 8, 32)
	if err != nil || mode > 0o777 {
		return httpx.Validation(map[string]string{"mode": "use three octal digits, e.g. 644"})
	}
	if err := h.root.Chmod(in.Path, uint32(mode)); err != nil {
		return fail(err)
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) zip(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Paths []string `json:"paths"`
		Dest  string   `json:"dest"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if len(in.Paths) == 0 || len(in.Paths) > h.lim.MaxBatchPaths {
		return httpx.Validation(map[string]string{"paths": "choose what to pack"})
	}
	for i := range in.Paths {
		if err := cleanAll(&in.Paths[i]); err != nil {
			return err
		}
	}
	if err := cleanAll(&in.Dest); err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(in.Dest), ".zip") {
		in.Dest += ".zip"
	}
	if err := h.root.Zip(in.Paths, in.Dest, fsroot.ArchiveLimits{MaxBytes: h.lim.MaxCopyBytes, MaxEntries: h.lim.MaxEntries}); err != nil {
		return fail(err)
	}
	httpx.JSON(w, 201, map[string]string{"path": "/" + in.Dest})
	return nil
}

func (h *Handler) extract(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Archive   string `json:"archive"`
		Dest      string `json:"dest"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := cleanAll(&in.Archive, &in.Dest); err != nil {
		return err
	}
	n, err := h.root.Extract(in.Archive, in.Dest, in.Overwrite, fsroot.ArchiveLimits{
		MaxBytes: h.lim.MaxCopyBytes, MaxEntries: h.lim.MaxEntries, MaxRatio: h.lim.MaxRatio,
	})
	if err != nil {
		return fail(err)
	}
	httpx.JSON(w, 200, map[string]any{"dest": "/" + in.Dest, "files": n})
	return nil
}
