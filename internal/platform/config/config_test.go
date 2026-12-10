package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoaderReadsTypedValues(t *testing.T) {
	l := FromMap(map[string]string{
		"NAME":     " panel ",
		"PORT":     "8080",
		"DEBUG":    "on",
		"TIMEOUT":  "15s",
		"UPSTREAM": "http://panel:8080/",
		"ORIGINS":  "https://m.example.com, ,https://my.example.com",
	})

	if got := l.String("NAME", ""); got != "panel" {
		t.Errorf("String = %q", got)
	}
	if got := l.Int("PORT", 0, 1, 65535); got != 8080 {
		t.Errorf("Int = %d", got)
	}
	if !l.Bool("DEBUG", false) {
		t.Error("Bool = false")
	}
	if got := l.Duration("TIMEOUT", time.Second); got != 15*time.Second {
		t.Errorf("Duration = %s", got)
	}
	if got := l.URL("UPSTREAM", ""); got != "http://panel:8080" {
		t.Errorf("URL = %q", got)
	}
	if got := l.List("ORIGINS", nil); len(got) != 2 || got[1] != "https://my.example.com" {
		t.Errorf("List = %q", got)
	}
	if got := l.String("MISSING", "fallback"); got != "fallback" {
		t.Errorf("default = %q", got)
	}
	if err := l.Err(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoaderCollectsEveryProblem(t *testing.T) {
	l := FromMap(map[string]string{
		"PORT":     "99999",
		"SECRET":   "short",
		"UPSTREAM": "ftp://x",
		"DEBUG":    "maybe",
	})
	l.Int("PORT", 0, 1, 65535)
	l.Secret("SECRET", 32)
	l.URL("UPSTREAM", "")
	l.Bool("DEBUG", false)
	l.Required("TOKEN")

	err := l.Err()
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, key := range []string{"PORT", "SECRET", "UPSTREAM", "DEBUG", "TOKEN"} {
		if !strings.Contains(err.Error(), key+":") {
			t.Errorf("error does not mention %s: %v", key, err)
		}
	}
}
