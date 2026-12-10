package panel

import (
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// File routes pass paths through unchanged: fsagent validates and confines
// them, and the panel has no business second-guessing with string checks.

func (s *Server) fileList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	l, err := s.Files.List(r.Context(), a.PanelUser, r.URL.Query().Get("path"))
	if err != nil {
		return fileErr(err)
	}
	httpx.JSON(w, http.StatusOK, l)
	return nil
}

func (s *Server) fileStat(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	e, err := s.Files.Stat(r.Context(), a.PanelUser, r.URL.Query().Get("path"))
	if err != nil {
		return fileErr(err)
	}
	httpx.JSON(w, http.StatusOK, e)
	return nil
}

func (s *Server) fileRead(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	t, err := s.Files.ReadText(r.Context(), a.PanelUser, r.URL.Query().Get("path"))
	if err != nil {
		return fileErr(err)
	}
	httpx.JSON(w, http.StatusOK, t)
	return nil
}

func (s *Server) fileSave(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Create  bool   `json:"create"` // a new file: refuse to replace one that appeared meanwhile
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	_, err = s.Files.Write(r.Context(), a.PanelUser, in.Path, strings.NewReader(in.Content), int64(len(in.Content)), !in.Create)
	if err := s.record(r, "file.save", in.Path, fileErr(err)); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"path": in.Path, "size": len(in.Content)})
	return nil
}

func (s *Server) fileDownload(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	p := r.URL.Query().Get("path")
	resp, err := s.Files.Download(r.Context(), a.PanelUser, p)
	if err != nil {
		return fileErr(err)
	}
	defer resp.Body.Close()

	name := path.Base("/" + strings.Trim(p, "/"))
	h := w.Header()
	// never rendered by the browser on our origin: always a download, never sniffed
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("X-Content-Type-Options", "nosniff")
	if n := resp.Header.Get("Content-Length"); n != "" {
		h.Set("Content-Length", n)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, resp.Body)
	return nil
}

// fileUpload streams the raw request body to fsagent: nothing is buffered in
// memory or on the panel's disk.
func (s *Server) fileUpload(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	p := q.Get("path")
	if r.ContentLength > s.MaxUpload {
		return httpx.ErrTooLarge
	}
	body := http.MaxBytesReader(w, r.Body, s.MaxUpload)
	n, err := s.Files.Write(r.Context(), a.PanelUser, p, body, r.ContentLength, q.Get("overwrite") == "1")
	if err := s.record(r, "file.upload", p, fileErr(err)); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"path": p, "size": n})
	return nil
}

func (s *Server) fileMkdir(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	err = s.Files.Mkdir(r.Context(), a.PanelUser, in.Path, false)
	if err := s.record(r, "file.mkdir", in.Path, fileErr(err)); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"path": in.Path})
	return nil
}

type fromTo struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *Server) fileRename(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in fromTo
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	err = s.Files.Rename(r.Context(), a.PanelUser, in.From, in.To)
	if err := s.record(r, "file.rename", in.From+" → "+in.To, fileErr(err)); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) fileCopy(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in fromTo
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	err = s.Files.Copy(r.Context(), a.PanelUser, in.From, in.To)
	if err := s.record(r, "file.copy", in.From+" → "+in.To, fileErr(err)); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) fileDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	res, err := s.Files.Delete(r.Context(), a.PanelUser, in.Paths)
	target := strings.Join(in.Paths, ", ")
	if len(target) > 300 {
		target = target[:300] + "… (" + strconv.Itoa(len(in.Paths)) + ")"
	}
	if err := s.record(r, "file.delete", target, fileErr(err)); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"results": res})
	return nil
}

func (s *Server) fileChmod(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	err = s.Files.Chmod(r.Context(), a.PanelUser, in.Path, in.Mode)
	if err := s.record(r, "file.chmod", in.Path+" "+in.Mode, fileErr(err)); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) fileZip(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Paths []string `json:"paths"`
		Dest  string   `json:"dest"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	out, err := s.Files.Zip(r.Context(), a.PanelUser, in.Paths, in.Dest)
	if err := s.record(r, "file.zip", in.Dest, fileErr(err)); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"path": out})
	return nil
}

func (s *Server) fileExtract(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Archive   string `json:"archive"`
		Dest      string `json:"dest"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	n, err := s.Files.Extract(r.Context(), a.PanelUser, in.Archive, in.Dest, in.Overwrite)
	if err := s.record(r, "file.extract", in.Archive+" → "+in.Dest, fileErr(err)); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dest": in.Dest, "files": n})
	return nil
}
