package proto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

var key = []byte("0123456789abcdef0123456789abcdef")

func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, Sign(key, "uxs1a2b3c", time.Now())); err != nil {
		t.Fatal(err)
	}
	buf.WriteString("GET /list HTTP/1.1\r\n") // the request that follows must stay unread
	h, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewVerifier(key).Verify(h); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), "GET /list") {
		t.Fatalf("read past the frame: %q", buf.String())
	}
}

func TestVerifyRejects(t *testing.T) {
	now := time.Now()
	good := Sign(key, "uxs1a2b3c", now)

	other := good
	other.User = "uxs9z8y7x" // swap the user, keep the MAC

	cases := map[string]Hello{
		"wrong key":   Sign([]byte("another-key-another-key-another-k"), "uxs1a2b3c", now),
		"swapped":     other,
		"too old":     Sign(key, "uxs1a2b3c", now.Add(-time.Minute)),
		"future":      Sign(key, "uxs1a2b3c", now.Add(time.Minute)),
		"too short":   Sign(key, "ab", now),
		"bad name":    Sign(key, "../etc", now),
		"empty":       {},
		"short nonce": {User: "uxs1a2b3c", TS: now.Unix(), Nonce: "x", MAC: good.MAC},
	}
	v := NewVerifier(key)
	for name, h := range cases {
		if err := v.Verify(h); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestReplayIsRejected(t *testing.T) {
	v := NewVerifier(key)
	h := Sign(key, "uxs1a2b3c", time.Now())
	if err := v.Verify(h); err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(h); !errors.Is(err, ErrRejected) {
		t.Fatal("replay accepted")
	}
}

func TestReadBoundsTheFrame(t *testing.T) {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], 1<<30)
	if _, err := Read(bytes.NewReader(hdr[:])); err == nil {
		t.Fatal("huge frame accepted")
	}
	binary.BigEndian.PutUint32(hdr[:], 0)
	if _, err := Read(bytes.NewReader(hdr[:])); err == nil {
		t.Fatal("empty frame accepted")
	}
}
