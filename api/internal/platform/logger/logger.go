// Package logger writes structured logs to stdout and copies warnings, errors and
// security events to a database sink through a bounded queue with one drainer
// (security.md §16), so a database outage cannot multiply goroutines.
package logger

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Level is the system_logs level. Its set is a CHECK constraint in the schema.
type Level string

// The three levels kept in the database.
const (
	LevelWarn     Level = "warn"
	LevelError    Level = "error"
	LevelSecurity Level = "security"
)

// Entry is one row for the sink.
type Entry struct {
	Level     Level
	Event     string
	Message   string
	RequestID string
	Attrs     map[string]any
}

// Sink stores entries. The repository implements it; this package imports no layer.
type Sink interface {
	WriteLog(ctx context.Context, e Entry) error
}

// sinkTimeout bounds one write of the drainer.
const sinkTimeout = 5 * time.Second

// Logger is safe for concurrent use.
type Logger struct {
	out       *slog.Logger
	requestID func(context.Context) string
	queue     chan Entry

	mu      sync.RWMutex // guards closed and started against Close
	closed  bool
	started bool
	done    chan struct{}
}

// New returns a Logger that writes to out. requestID reads the request id from a
// context and returns "" when there is none.
func New(out *slog.Logger, requestID func(context.Context) string, queueSize int) *Logger {
	return &Logger{
		out:       out,
		requestID: requestID,
		queue:     make(chan Entry, queueSize),
		done:      make(chan struct{}),
	}
}

// Start begins copying entries to sink. Only the first call starts a drainer.
func (l *Logger) Start(sink Sink) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started || l.closed {
		return
	}
	l.started = true
	go l.drain(sink)
}

// Slog returns the stdout logger, for request logs and boot lines that are not kept in
// the database.
func (l *Logger) Slog() *slog.Logger { return l.out }

// Warn logs a warning and keeps it.
func (l *Logger) Warn(ctx context.Context, event, msg string, attrs ...slog.Attr) {
	l.log(ctx, LevelWarn, slog.LevelWarn, event, msg, attrs)
}

// Error logs an error and keeps it.
func (l *Logger) Error(ctx context.Context, event, msg string, attrs ...slog.Attr) {
	l.log(ctx, LevelError, slog.LevelError, event, msg, attrs)
}

// Security logs a security event (auth attempts, token reuse, permission denials) and
// keeps it for the retention period.
func (l *Logger) Security(ctx context.Context, event, msg string, attrs ...slog.Attr) {
	l.log(ctx, LevelSecurity, slog.LevelWarn, event, msg, attrs)
}

func (l *Logger) log(ctx context.Context, lvl Level, slvl slog.Level, event, msg string, attrs []slog.Attr) {
	reqID := l.requestID(ctx)
	all := make([]slog.Attr, 0, len(attrs)+3)
	all = append(all, slog.String("event", event), slog.String("kind", string(lvl)))
	if reqID != "" {
		all = append(all, slog.String("request_id", reqID))
	}
	all = append(all, attrs...)
	l.out.LogAttrs(ctx, slvl, msg, all...)

	e := Entry{Level: lvl, Event: event, Message: msg, RequestID: reqID, Attrs: attrMap(attrs)}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed || !l.started {
		return
	}
	select {
	case l.queue <- e:
	default:
		l.out.Warn("log queue full, entry dropped", "event", event)
	}
}

func (l *Logger) drain(sink Sink) {
	defer close(l.done)
	for e := range l.queue {
		ctx, cancel := context.WithTimeout(context.Background(), sinkTimeout)
		if err := sink.WriteLog(ctx, e); err != nil {
			l.out.Warn("log sink write failed", "event", e.Event, "error", err)
		}
		cancel()
	}
}

// Close stops accepting entries and waits until the queued ones are written, or ctx ends.
func (l *Logger) Close(ctx context.Context) error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	started := l.started
	close(l.queue)
	l.mu.Unlock()
	if !started {
		return nil
	}
	select {
	case <-l.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("logger: flush: %w", ctx.Err())
	}
}

func attrMap(attrs []slog.Attr) map[string]any {
	if len(attrs) == 0 {
		return nil
	}
	m := make(map[string]any, len(attrs))
	for _, a := range attrs {
		m[a.Key] = a.Value.Resolve().Any()
	}
	return m
}
