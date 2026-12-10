// Package fsclient is the panel's client for fsagent.
package fsclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/fsagent/proto"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// Client talks to fsagent over its unix socket. Each request opens a new
// connection whose handshake names the hosting user, so a connection can never
// be reused for another customer.
type Client struct {
	key  []byte
	http *http.Client
}

type userKey struct{}

// ErrUnavailable means the agent could not be reached.
var ErrUnavailable = errors.New("file service unavailable")

// New returns a Client for the agent listening on socket.
func New(socket string, key []byte) *Client {
	c := &Client{key: key}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	c.http = &http.Client{Transport: &http.Transport{
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 10 * time.Minute, // extract and copy of large trees
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			user, _ := ctx.Value(userKey{}).(string)
			if !proto.UserRE.MatchString(user) {
				return nil, errors.New("fsclient: no hosting user in context")
			}
			conn, err := dialer.DialContext(ctx, "unix", socket)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
			if err := proto.Write(conn, proto.Sign(c.key, user, time.Now())); err != nil {
				conn.Close()
				return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
			return conn, nil
		},
	}}
	return c
}

func (c *Client) do(ctx context.Context, user, method, path string, q url.Values, body io.Reader, contentLength int64) (*http.Response, error) {
	u := "http://fsagent" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(context.WithValue(ctx, userKey{}, user), method, u, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = contentLength
		if method != http.MethodPut {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Content-Type", "application/octet-stream")
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) && errors.Is(ue.Err, ErrUnavailable) {
			return nil, httpx.ErrUnavailable.WithCause(err)
		}
		return nil, httpx.ErrUnavailable.WithCause(err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		return nil, decodeError(resp)
	}
	return resp, nil
}

func decodeError(resp *http.Response) error {
	var out struct {
		Error httpx.Error `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out) != nil || out.Error.Code == "" {
		return httpx.ErrInternal.WithCause(fmt.Errorf("fsagent: HTTP %d", resp.StatusCode))
	}
	e := out.Error
	e.Status = resp.StatusCode
	switch e.Code {
	case "handshake_rejected", "unknown_user", "busy":
		// configuration or capacity problems, not something the customer did
		if e.Code == "busy" {
			return httpx.ErrRateLimited
		}
		return httpx.ErrUnavailable.WithCause(fmt.Errorf("fsagent: %s", e.Code))
	}
	return &e
}

func (c *Client) json(ctx context.Context, user, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	var n int64
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, n = bytes.NewReader(b), int64(len(b))
	}
	resp, err := c.do(ctx, user, method, path, q, body, n)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out); err != nil {
		return httpx.ErrInternal.WithCause(err)
	}
	return nil
}

// Entry is a directory entry.
type Entry struct {
	Name     string    `json:"name"`
	Type     string    `json:"type"`
	Size     int64     `json:"size"`
	Mode     string    `json:"mode"`
	Modified time.Time `json:"modified"`
	Target   string    `json:"target,omitempty"`
}

// Listing is the content of a directory.
type Listing struct {
	Path      string  `json:"path"`
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

// List returns directory p.
func (c *Client) List(ctx context.Context, user, p string) (*Listing, error) {
	var out Listing
	return &out, c.json(ctx, user, http.MethodGet, "/list", url.Values{"path": {p}}, nil, &out)
}

// Stat describes p.
func (c *Client) Stat(ctx context.Context, user, p string) (*Entry, error) {
	var out Entry
	return &out, c.json(ctx, user, http.MethodGet, "/stat", url.Values{"path": {p}}, nil, &out)
}

// Text is an editable file.
type Text struct {
	Path     string    `json:"path"`
	Content  string    `json:"content"`
	Size     int       `json:"size"`
	Modified time.Time `json:"modified"`
}

// ReadText returns a small UTF-8 file for editing.
func (c *Client) ReadText(ctx context.Context, user, p string) (*Text, error) {
	var out Text
	return &out, c.json(ctx, user, http.MethodGet, "/read", url.Values{"path": {p}, "text": {"1"}}, nil, &out)
}

// Download streams p. The caller closes the response body.
func (c *Client) Download(ctx context.Context, user, p string) (*http.Response, error) {
	return c.do(ctx, user, http.MethodGet, "/read", url.Values{"path": {p}}, nil, 0)
}

// Write stores body at p (size -1 when unknown).
func (c *Client) Write(ctx context.Context, user, p string, body io.Reader, size int64, overwrite bool) (int64, error) {
	q := url.Values{"path": {p}}
	if overwrite {
		q.Set("overwrite", "1")
	}
	if body == nil {
		body = http.NoBody
		size = 0
	}
	resp, err := c.do(ctx, user, http.MethodPut, "/write", q, body, size)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var out struct {
		Size int64 `json:"size"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out)
	return out.Size, nil
}

// Mkdir creates directory p.
func (c *Client) Mkdir(ctx context.Context, user, p string, parents bool) error {
	return c.json(ctx, user, http.MethodPost, "/mkdir", nil, map[string]any{"path": p, "parents": parents}, nil)
}

// Rename moves from to to.
func (c *Client) Rename(ctx context.Context, user, from, to string) error {
	return c.json(ctx, user, http.MethodPost, "/rename", nil, map[string]string{"from": from, "to": to}, nil)
}

// Copy duplicates from at to.
func (c *Client) Copy(ctx context.Context, user, from, to string) error {
	return c.json(ctx, user, http.MethodPost, "/copy", nil, map[string]string{"from": from, "to": to}, nil)
}

// Result is a per-path outcome of a batch operation.
type Result struct {
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
}

// Delete removes paths and reports each outcome.
func (c *Client) Delete(ctx context.Context, user string, paths []string) ([]Result, error) {
	var out struct {
		Results []Result `json:"results"`
	}
	err := c.json(ctx, user, http.MethodPost, "/delete", nil, map[string]any{"paths": paths}, &out)
	return out.Results, err
}

// Chmod sets permissions ("644").
func (c *Client) Chmod(ctx context.Context, user, p, mode string) error {
	return c.json(ctx, user, http.MethodPost, "/chmod", nil, map[string]string{"path": p, "mode": mode}, nil)
}

// Zip packs paths into dest and returns the archive path.
func (c *Client) Zip(ctx context.Context, user string, paths []string, dest string) (string, error) {
	var out struct {
		Path string `json:"path"`
	}
	err := c.json(ctx, user, http.MethodPost, "/zip", nil, map[string]any{"paths": paths, "dest": dest}, &out)
	return out.Path, err
}

// Extract unpacks archive into dest and returns the number of files written.
func (c *Client) Extract(ctx context.Context, user, archive, dest string, overwrite bool) (int, error) {
	var out struct {
		Files int `json:"files"`
	}
	err := c.json(ctx, user, http.MethodPost, "/extract", nil,
		map[string]any{"archive": archive, "dest": dest, "overwrite": overwrite}, &out)
	return out.Files, err
}
