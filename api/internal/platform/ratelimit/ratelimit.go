// Package ratelimit holds token buckets keyed by string. The Store interface is the seam
// for a shared store: Memory is per process, so N instances allow N times the limit.
// Redis is the planned second implementation for multi-instance deployments.
package ratelimit

import (
	"context"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Limit is a bucket of Burst tokens refilled evenly over Per.
type Limit struct {
	Burst int
	Per   time.Duration
}

// Store decides whether one more event under key fits its limit.
type Store interface {
	// Allow reports whether the event is allowed and, when it is not, how long until it
	// would be.
	Allow(ctx context.Context, key string, l Limit) (bool, time.Duration, error)
}

// Memory is an in-process Store. A janitor drops buckets idle for longer than IdleTTL so
// the map does not grow with every address ever seen.
type Memory struct {
	now     func() time.Time
	idleTTL time.Duration

	mu      sync.Mutex // guards buckets
	buckets map[string]*bucket

	stop chan struct{}
	done chan struct{}
	once sync.Once
}

type bucket struct {
	lim      *rate.Limiter
	lastSeen time.Time
}

// NewMemory starts a Memory store and its janitor. Call Close to stop the janitor.
func NewMemory(idleTTL time.Duration) *Memory {
	m := newMemory(idleTTL, time.Now)
	go m.janitor(idleTTL / 2)
	return m
}

func newMemory(idleTTL time.Duration, now func() time.Time) *Memory {
	return &Memory{
		now:     now,
		idleTTL: idleTTL,
		buckets: make(map[string]*bucket),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
}

// Allow implements Store.
func (m *Memory) Allow(_ context.Context, key string, l Limit) (bool, time.Duration, error) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.buckets[key]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(rate.Every(l.Per/time.Duration(l.Burst)), l.Burst)}
		m.buckets[key] = b
	}
	b.lastSeen = now
	res := b.lim.ReserveN(now, 1)
	if !res.OK() {
		return false, l.Per, nil
	}
	if d := res.DelayFrom(now); d > 0 {
		res.CancelAt(now)
		return false, d, nil
	}
	return true, 0, nil
}

// Sweep drops the buckets idle for longer than the idle TTL.
func (m *Memory) Sweep() {
	cutoff := m.now().Add(-m.idleTTL)
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, b := range m.buckets {
		if b.lastSeen.Before(cutoff) {
			delete(m.buckets, k)
		}
	}
}

func (m *Memory) janitor(every time.Duration) {
	defer close(m.done)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.Sweep()
		}
	}
}

// Close stops the janitor and waits for it. Safe to call more than once.
func (m *Memory) Close() {
	m.once.Do(func() {
		close(m.stop)
		<-m.done
	})
}
