// Package proto is the handshake between the panel and fsagent.
//
// Every connection to the agent's unix socket starts with one frame naming the
// hosting user the connection acts for:
//
//	uint32 big-endian length | JSON {"user","ts","nonce","mac"}
//
// mac = HMAC-SHA256(key, "fsagent/v1\n" + user + "\n" + ts + "\n" + nonce), hex.
// The socket is already restricted by file permissions; the MAC makes sure only
// a holder of the shared key (the panel) can choose the user, and the timestamp
// and nonce stop a captured frame from being replayed. After the frame the
// connection carries exactly one HTTP/1.1 request.
package proto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// MaxFrame bounds the handshake so a client cannot make the agent allocate much.
const MaxFrame = 1024

// MaxSkew is how far the frame timestamp may be from the agent's clock.
const MaxSkew = 30 * time.Second

// UserRE is the shape of hosting user names accepted anywhere in the agent.
var UserRE = regexp.MustCompile(`^[a-z][a-z0-9_]{2,31}$`)

// Hello is the handshake frame.
type Hello struct {
	User  string `json:"user"`
	TS    int64  `json:"ts"`
	Nonce string `json:"nonce"`
	MAC   string `json:"mac"`
}

func mac(key []byte, user string, ts int64, nonce string) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "fsagent/v1\n%s\n%s\n%s", user, strconv.FormatInt(ts, 10), nonce)
	return hex.EncodeToString(m.Sum(nil))
}

// Sign builds a frame for user.
func Sign(key []byte, user string, now time.Time) Hello {
	var n [16]byte
	_, _ = rand.Read(n[:])
	h := Hello{User: user, TS: now.Unix(), Nonce: hex.EncodeToString(n[:])}
	h.MAC = mac(key, h.User, h.TS, h.Nonce)
	return h
}

// Write sends a frame.
func Write(w io.Writer, h Hello) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if len(b) > MaxFrame {
		return errors.New("fsagent: frame too large")
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
	if _, err := w.Write(append(hdr[:], b...)); err != nil {
		return err
	}
	return nil
}

// Read reads one frame without reading past it.
func Read(r io.Reader) (Hello, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Hello{}, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > MaxFrame {
		return Hello{}, errors.New("fsagent: bad frame length")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return Hello{}, err
	}
	var h Hello
	if err := json.Unmarshal(b, &h); err != nil {
		return Hello{}, errors.New("fsagent: bad frame")
	}
	return h, nil
}

// ErrRejected covers every reason a frame is refused.
var ErrRejected = errors.New("fsagent: handshake rejected")

// Verifier checks frames and remembers recent nonces.
type Verifier struct {
	key []byte
	now func() time.Time

	mu   sync.Mutex
	seen map[string]time.Time
}

// NewVerifier returns a Verifier for key.
func NewVerifier(key []byte) *Verifier {
	return &Verifier{key: key, now: time.Now, seen: map[string]time.Time{}}
}

// Verify accepts a frame once.
func (v *Verifier) Verify(h Hello) error {
	if !UserRE.MatchString(h.User) || len(h.Nonce) != 32 || len(h.MAC) != 64 {
		return ErrRejected
	}
	if !hmac.Equal([]byte(mac(v.key, h.User, h.TS, h.Nonce)), []byte(h.MAC)) {
		return ErrRejected
	}
	now := v.now()
	ts := time.Unix(h.TS, 0)
	if ts.Before(now.Add(-MaxSkew)) || ts.After(now.Add(MaxSkew)) {
		return ErrRejected
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if _, dup := v.seen[h.Nonce]; dup {
		return ErrRejected
	}
	// a nonce only needs remembering while its timestamp is acceptable
	if len(v.seen) > 4096 {
		for n, t := range v.seen {
			if now.Sub(t) > 2*MaxSkew {
				delete(v.seen, n)
			}
		}
	}
	if len(v.seen) > 100_000 {
		return ErrRejected // flood: refuse rather than grow without bound
	}
	v.seen[h.Nonce] = now
	return nil
}
