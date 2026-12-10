package panel

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	labelRE    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	tldRE      = regexp.MustCompile(`^([a-z]{2,63}|xn--[a-z0-9-]{1,59})$`)
	dbNameRE   = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	ftpNameRE  = regexp.MustCompile(`^[a-z0-9_.-]{2,32}$`)
	localRE    = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,62}[a-z0-9])?$`)
	cronPartRE = regexp.MustCompile(`^[0-9*/,-]{1,40}$`)
	phpRE      = regexp.MustCompile(`^[0-9]\.[0-9]$`)
)

// domain normalises and validates a host name (punycode for IDN).
func domain(s string) (string, bool) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	if len(d) < 3 || len(d) > 253 {
		return "", false
	}
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return "", false
	}
	for _, l := range labels {
		if !labelRE.MatchString(l) {
			return "", false
		}
	}
	if !tldRE.MatchString(labels[len(labels)-1]) {
		return "", false
	}
	return d, true
}

// strongPassword mirrors the server's policy closely enough to give a clear
// message before ISPmanager rejects the value with a generic one.
func strongPassword(p string) (string, bool) {
	if len(p) < 10 {
		return "must be at least 10 characters", false
	}
	if len(p) > 64 {
		return "must be at most 64 characters", false
	}
	var lower, upper, digit bool
	for _, r := range p {
		switch {
		case r > unicode.MaxASCII || unicode.IsControl(r) || unicode.IsSpace(r):
			return "use Latin letters, digits and symbols only", false
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		}
	}
	if !lower || !upper || !digit {
		return "needs lower- and upper-case letters and a digit", false
	}
	return "", true
}

// cronSchedule validates the five crontab fields.
func cronSchedule(fields []string) bool {
	if len(fields) != 5 {
		return false
	}
	for _, f := range fields {
		if !cronPartRE.MatchString(f) {
			return false
		}
	}
	return true
}

// cronCommand refuses multi-line commands: one line is one crontab entry.
func cronCommand(c string) (string, bool) {
	c = strings.TrimSpace(c)
	if c == "" || len(c) > 1000 || strings.ContainsAny(c, "\r\n\x00") {
		return "", false
	}
	return c, true
}
