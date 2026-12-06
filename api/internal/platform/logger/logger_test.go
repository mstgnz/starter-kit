package logger

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

type ctxKey struct{}

func reqID(ctx context.Context) string {
	s, _ := ctx.Value(ctxKey{}).(string)
	return s
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type memSink struct {
	mu      sync.Mutex
	entries []Entry
	fail    bool
	block   chan struct{}
}

func (m *memSink) WriteLog(ctx context.Context, e Entry) error {
	if m.block != nil {
		select {
		case <-m.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if m.fail {
		return errors.New("db down")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
	return nil
}

func newLogger(queue int) (*Logger, *syncBuf) {
	out := &syncBuf{}
	return New(slog.New(slog.NewJSONHandler(out, nil)), reqID, queue), out
}

func TestLogger_KeepsEntriesWithTheRequestID(t *testing.T) {
	l, out := newLogger(8)
	sink := &memSink{}
	l.Start(sink)
	l.Start(&memSink{}) // a second Start starts nothing
	ctx := context.WithValue(context.Background(), ctxKey{}, "req-7")
	l.Security(ctx, "auth.login_failed", "login failed", slog.String("ip", "192.0.2.1"))
	l.Error(context.Background(), "x.error", "boom")
	l.Warn(context.Background(), "x.warn", "careful", slog.Int("n", 3))
	if err := l.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sink.entries) != 3 {
		t.Fatalf("entries = %+v", sink.entries)
	}
	e := sink.entries[0]
	if e.Level != LevelSecurity || e.Event != "auth.login_failed" || e.RequestID != "req-7" || e.Attrs["ip"] != "192.0.2.1" {
		t.Fatalf("entry = %+v", e)
	}
	if sink.entries[1].Level != LevelError || sink.entries[1].Attrs != nil || sink.entries[2].Attrs["n"] != int64(3) {
		t.Fatalf("entries = %+v", sink.entries)
	}
	if s := out.String(); !strings.Contains(s, `"request_id":"req-7"`) || !strings.Contains(s, `"kind":"security"`) {
		t.Fatalf("stdout = %s", s)
	}
	if l.Slog() == nil {
		t.Fatal("no stdout logger")
	}
}

func TestLogger_NothingQueuedBeforeStartOrAfterClose(t *testing.T) {
	l, _ := newLogger(1)
	l.Error(context.Background(), "before", "not kept")
	if len(l.queue) != 0 {
		t.Fatal("queued before Start")
	}
	if err := l.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	l.Start(&memSink{}) // after Close: no drainer
	l.Error(context.Background(), "after", "not kept")
	if err := l.Close(context.Background()); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestLogger_FullQueueDropsWithAWarning(t *testing.T) {
	l, out := newLogger(1)
	sink := &memSink{block: make(chan struct{})}
	l.Start(sink)
	for range 5 {
		l.Error(context.Background(), "flood", "x")
	}
	close(sink.block)
	if err := l.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "log queue full") {
		t.Fatal("drop not reported")
	}
	if len(sink.entries) == 0 || len(sink.entries) > 2 {
		t.Fatalf("kept %d entries with one queue slot and one in flight", len(sink.entries))
	}
}

func TestLogger_SinkFailureIsReportedAndDrainingGoesOn(t *testing.T) {
	l, out := newLogger(4)
	l.Start(&memSink{fail: true})
	l.Error(context.Background(), "a", "x")
	l.Error(context.Background(), "b", "x")
	if err := l.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "log sink write failed") != 2 {
		t.Fatalf("stdout = %s", out.String())
	}
}

func TestLogger_CloseGivesUpAtItsDeadline(t *testing.T) {
	l, _ := newLogger(4)
	sink := &memSink{block: make(chan struct{})}
	l.Start(sink)
	l.Error(context.Background(), "stuck", "x")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := l.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	close(sink.block)
	<-l.done
}

// Logging from many goroutines while Close runs never sends on a closed queue.
func TestLogger_ConcurrentLogAndClose(t *testing.T) {
	l, _ := newLogger(16)
	l.Start(&memSink{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			for range 50 {
				l.Warn(context.Background(), "w", "x")
			}
		})
	}
	if err := l.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}
