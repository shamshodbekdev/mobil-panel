// Package config reads service configuration from the environment.
//
// Every service describes its settings as a struct filled through a Loader. The
// loader collects all problems instead of stopping at the first one, so a broken
// deployment reports every missing or malformed variable in a single log line.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Loader reads typed values from a lookup function (os.LookupEnv by default).
type Loader struct {
	lookup func(string) (string, bool)
	errs   []error
}

// New returns a Loader backed by the process environment.
func New() *Loader { return &Loader{lookup: os.LookupEnv} }

// FromMap returns a Loader backed by a map; used in tests.
func FromMap(values map[string]string) *Loader {
	return &Loader{lookup: func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}}
}

func (l *Loader) raw(key string) (string, bool) {
	v, ok := l.lookup(key)
	if !ok {
		return "", false
	}
	v = strings.TrimSpace(v)
	return v, v != ""
}

func (l *Loader) fail(key, format string, args ...any) {
	l.errs = append(l.errs, fmt.Errorf("%s: %s", key, fmt.Sprintf(format, args...)))
}

// String returns the value of key, or def when it is unset.
func (l *Loader) String(key, def string) string {
	if v, ok := l.raw(key); ok {
		return v
	}
	return def
}

// Required returns the value of key and records an error when it is unset.
func (l *Loader) Required(key string) string {
	v, ok := l.raw(key)
	if !ok {
		l.fail(key, "is required")
	}
	return v
}

// Secret is Required plus a minimum length, so a placeholder never reaches production.
func (l *Loader) Secret(key string, minLen int) string {
	v := l.Required(key)
	if v != "" && len(v) < minLen {
		l.fail(key, "must be at least %d characters", minLen)
	}
	return v
}

// Int returns key as an integer within [min, max].
func (l *Loader) Int(key string, def, min, max int) int {
	v, ok := l.raw(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		l.fail(key, "must be an integer between %d and %d", min, max)
		return def
	}
	return n
}

// Bool accepts 1/0, true/false, yes/no, on/off.
func (l *Loader) Bool(key string, def bool) bool {
	v, ok := l.raw(key)
	if !ok {
		return def
	}
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	l.fail(key, "must be a boolean")
	return def
}

// Duration parses Go duration syntax ("30s", "5m").
func (l *Loader) Duration(key string, def time.Duration) time.Duration {
	v, ok := l.raw(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		l.fail(key, "must be a positive duration such as 30s")
		return def
	}
	return d
}

// URL parses an absolute http(s) URL without a trailing slash.
func (l *Loader) URL(key, def string) string {
	v := l.String(key, def)
	if v == "" {
		l.fail(key, "is required")
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		l.fail(key, "must be an absolute http(s) URL")
		return v
	}
	return strings.TrimRight(v, "/")
}

// Endpoint parses an optional connection URL whose scheme is one of schemes,
// such as redis://:password@redis:6379/6. Empty means "not configured". The
// value is never echoed back in errors: it usually carries a password.
func (l *Loader) Endpoint(key string, schemes ...string) string {
	v, ok := l.raw(key)
	if !ok {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || !slices.Contains(schemes, u.Scheme) {
		l.fail(key, "must be a %s URL", strings.Join(schemes, " or "))
		return ""
	}
	return v
}

// List splits a comma-separated value, dropping empty items.
func (l *Loader) List(key string, def []string) []string {
	v, ok := l.raw(key)
	if !ok {
		return def
	}
	var out []string
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// Err reports every problem found so far.
func (l *Loader) Err() error { return errors.Join(l.errs...) }
