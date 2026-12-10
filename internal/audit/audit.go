// Package audit records what customers change through the panel.
//
// Events go to a Redis stream; the insights service consumes it to build each
// customer's activity feed. Publishing never fails a request: a lost audit line
// is logged, a failed customer action is worse.
package audit

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// Event is one change.
type Event struct {
	Time      time.Time
	UserID    string
	AccountID string
	PanelUser string
	Action    string // "site.php_version", "file.delete", ...
	Target    string // what was changed: a domain, a path, a database name
	OK        bool
	ErrorCode string
	RequestID string
	IP        string
}

// Publisher records events.
type Publisher interface {
	Publish(ctx context.Context, e Event)
}

// Nop discards events.
type Nop struct{}

// Publish implements Publisher.
func (Nop) Publish(context.Context, Event) {}

// Stream writes events to a capped Redis stream.
type Stream struct {
	rdb    *redis.Client
	stream string
	maxLen int64
	log    *slog.Logger
}

// NewStream returns a Stream publisher.
func NewStream(rdb *redis.Client, stream string, maxLen int64, log *slog.Logger) *Stream {
	return &Stream{rdb: rdb, stream: stream, maxLen: maxLen, log: log}
}

// Publish implements Publisher.
func (s *Stream) Publish(ctx context.Context, e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	ok := "1"
	if !e.OK {
		ok = "0"
	}
	// detached from the request: a client that hangs up must not cancel the record
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	err := s.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: s.stream,
		MaxLen: s.maxLen,
		Approx: true,
		Values: map[string]any{
			"v":          "1",
			"ts":         e.Time.UTC().Format(time.RFC3339Nano),
			"user_id":    e.UserID,
			"account_id": e.AccountID,
			"panel_user": e.PanelUser,
			"action":     e.Action,
			"target":     e.Target,
			"ok":         ok,
			"error":      e.ErrorCode,
			"request_id": e.RequestID,
			"ip":         e.IP,
		},
	}).Err()
	if err != nil {
		s.log.Warn("audit publish failed", slog.String("action", e.Action), slog.Any("error", err))
	}
}
