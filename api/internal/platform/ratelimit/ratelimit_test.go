package ratelimit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestMemory_BucketRefillsEvenly(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	m := newMemory(time.Hour, c.now)
	ctx := context.Background()
	l := Limit{Burst: 3, Per: time.Minute}
	for i := range 3 {
		if ok, _, _ := m.Allow(ctx, "k", l); !ok {
			t.Fatalf("event %d refused inside the burst", i)
		}
	}
	ok, wait, err := m.Allow(ctx, "k", l)
	if ok || err != nil || wait <= 0 || wait > 20*time.Second {
		t.Fatalf("over the burst: ok=%v wait=%v err=%v", ok, wait, err)
	}
	if ok, _, _ := m.Allow(ctx, "other", l); !ok {
		t.Fatal("keys share a bucket")
	}
	c.add(20 * time.Second)
	if ok, _, _ := m.Allow(ctx, "k", l); !ok {
		t.Fatal("one token not refilled after Per/Burst")
	}
	if ok, _, _ := m.Allow(ctx, "k", l); ok {
		t.Fatal("a refused event consumed no token, so only one should be back")
	}
}

// Concurrent callers on one key get exactly the burst.
func TestMemory_ConcurrentCallersShareOneBurst(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	m := newMemory(time.Hour, c.now)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		allowed int
	)
	for range 50 {
		wg.Go(func() {
			ok, _, _ := m.Allow(context.Background(), "k", Limit{Burst: 5, Per: time.Hour})
			if ok {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if allowed != 5 {
		t.Fatalf("allowed = %d, want 5", allowed)
	}
}

func TestMemory_JanitorDropsIdleBuckets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewMemory(time.Minute)
		defer m.Close()
		if ok, _, _ := m.Allow(context.Background(), "k", Limit{Burst: 1, Per: time.Hour}); !ok {
			t.Fatal("first event refused")
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		m.mu.Lock()
		n := len(m.buckets)
		m.mu.Unlock()
		if n != 0 {
			t.Fatalf("%d idle buckets kept", n)
		}
		if ok, _, _ := m.Allow(context.Background(), "k", Limit{Burst: 1, Per: time.Hour}); !ok {
			t.Fatal("a dropped bucket starts full")
		}
		m.Close() // twice is safe
	})
}

type failingStore struct{}

func (failingStore) Allow(context.Context, string, Limit) (bool, time.Duration, error) {
	return false, 0, errors.New("store down")
}

type recordingStore struct{ keys []string }

func (r *recordingStore) Allow(_ context.Context, key string, _ Limit) (bool, time.Duration, error) {
	r.keys = append(r.keys, key)
	return len(r.keys) == 1, time.Second, nil
}

func TestLimiter(t *testing.T) {
	if _, err := NewLimiter(&recordingStore{}, map[string]Limit{"x": {Burst: 0, Per: time.Second}}); err == nil {
		t.Fatal("zero burst accepted")
	}
	if _, err := NewLimiter(&recordingStore{}, map[string]Limit{"x": {Burst: 1}}); err == nil {
		t.Fatal("zero window accepted")
	}
	rs := &recordingStore{}
	l, err := NewLimiter(rs, map[string]Limit{"login": {Burst: 1, Per: time.Minute}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := l.Check(ctx, "login", "a@x.test"); err != nil {
		t.Fatal(err)
	}
	err = l.Check(ctx, "login", "a@x.test")
	var ex *Exceeded
	if !errors.Is(err, ErrLimited) || !errors.As(err, &ex) || ex.Name != "login" || ex.RetryAfter != time.Second {
		t.Fatalf("err = %v", err)
	}
	if ex.Error() == "" || rs.keys[0] != "login:a@x.test" {
		t.Fatalf("key = %q", rs.keys[0])
	}
	if err := l.Check(ctx, "nope", "k"); !errors.Is(err, ErrUnknownLimit) {
		t.Fatalf("unknown: err = %v", err)
	}
	down, _ := NewLimiter(failingStore{}, map[string]Limit{"x": {Burst: 1, Per: time.Second}})
	if err := down.Check(ctx, "x", "k"); err == nil || errors.Is(err, ErrLimited) {
		t.Fatalf("store failure: err = %v", err)
	}
}
