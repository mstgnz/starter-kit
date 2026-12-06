package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeStore holds a number of deletable rows per job and deletes them in batches.
type fakeStore struct {
	mu      sync.Mutex
	rows    map[string]int64
	calls   map[string]int
	fail    map[string]bool
	panics  bool
	block   chan struct{}
	gotDays int
}

func newFakeStore(refresh, action, logs int64) *fakeStore {
	return &fakeStore{
		rows:  map[string]int64{"refresh": refresh, "action": action, "logs": logs},
		calls: map[string]int{}, fail: map[string]bool{},
	}
}

func (f *fakeStore) del(ctx context.Context, job string, batch int) (int64, error) {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.panics {
		panic("store exploded")
	}
	f.calls[job]++
	if f.fail[job] {
		return 0, errors.New("db down")
	}
	n := min(f.rows[job], int64(batch))
	f.rows[job] -= n
	return n, nil
}

func (f *fakeStore) DeleteExpiredRefreshTokens(ctx context.Context, batch int) (int64, error) {
	return f.del(ctx, "refresh", batch)
}

func (f *fakeStore) DeleteExpiredActionTokens(ctx context.Context, batch int) (int64, error) {
	return f.del(ctx, "action", batch)
}

func (f *fakeStore) DeleteOldLogs(ctx context.Context, days, batch int) (int64, error) {
	f.mu.Lock()
	f.gotDays = days
	f.mu.Unlock()
	return f.del(ctx, "logs", batch)
}

func (f *fakeStore) left(job string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rows[job]
}

type recLog struct {
	mu     sync.Mutex
	events []string
}

func (l *recLog) Error(_ context.Context, event, _ string, _ ...slog.Attr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *recLog) has(e string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.events, e)
}

var discard = slog.New(slog.DiscardHandler)

func TestRunOnce_DeletesInBatchesUntilAShortOne(t *testing.T) {
	f := newFakeStore(2*BatchSize+5, BatchSize, 0)
	New(f, &recLog{}, discard, 90).RunOnce(context.Background())
	if f.left("refresh") != 0 || f.left("action") != 0 {
		t.Fatalf("left = %v", f.rows)
	}
	// 2 full batches and the short one; a full batch then an empty one.
	if f.calls["refresh"] != 3 || f.calls["action"] != 2 || f.calls["logs"] != 1 || f.gotDays != 90 {
		t.Fatalf("calls = %v, days %d", f.calls, f.gotDays)
	}
}

func TestRunOnce_AFailedJobIsLoggedAndTheOthersRun(t *testing.T) {
	f := newFakeStore(5, 5, 5)
	f.fail["refresh"] = true
	log := &recLog{}
	New(f, log, discard, 90).RunOnce(context.Background())
	if !log.has("scheduler.cleanup_failed") || f.left("action") != 0 || f.left("logs") != 0 {
		t.Fatalf("events %v, left %v", log.events, f.rows)
	}
}

func TestRunOnce_StopsAtTheBatchCap(t *testing.T) {
	f := newFakeStore(int64(maxBatches+5)*BatchSize, 0, 0)
	New(f, &recLog{}, discard, 90).RunOnce(context.Background())
	if f.calls["refresh"] != maxBatches || f.left("refresh") != 5*BatchSize {
		t.Fatalf("calls %d, left %d", f.calls["refresh"], f.left("refresh"))
	}
}

func TestLoop_RunsNowThenEveryIntervalAndSurvivesAPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeStore(0, 0, 0)
		f.panics = true
		log := &recLog{}
		s := New(f, log, discard, 90)
		s.Start()
		s.Start() // a second Start starts nothing
		synctest.Wait()
		if !log.has("scheduler.panic") {
			t.Fatalf("panic not logged: %v", log.events)
		}
		f.mu.Lock()
		f.panics = false
		f.mu.Unlock()
		time.Sleep(Interval)
		synctest.Wait()
		f.mu.Lock()
		calls := f.calls["refresh"]
		f.mu.Unlock()
		if calls != 1 {
			t.Fatalf("calls after one interval = %d", calls)
		}
		if err := s.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := s.Stop(context.Background()); err != nil {
			t.Fatalf("second stop: %v", err)
		}
	})
}

func TestStop_BeforeStartAndAtItsDeadline(t *testing.T) {
	if err := New(newFakeStore(0, 0, 0), &recLog{}, discard, 90).Stop(context.Background()); err != nil {
		t.Fatalf("stop before start: %v", err)
	}
	synctest.Test(t, func(t *testing.T) {
		f := newFakeStore(1, 0, 0)
		f.block = make(chan struct{})
		s := New(f, &recLog{}, discard, 90)
		s.Start()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		// Stop cancels the run's context, so the blocked batch returns at once.
		if err := s.Stop(ctx); err != nil {
			t.Fatalf("stop: %v", err)
		}
	})
}
