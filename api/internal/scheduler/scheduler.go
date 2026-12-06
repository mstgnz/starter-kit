// Package scheduler runs the hourly cleanup: refresh and action tokens a day past their
// expiry, and kept logs past the retention period. Every delete is idempotent, so two
// instances running it at once is harmless.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Sizes of one run.
const (
	Interval   = time.Hour
	BatchSize  = 1000
	maxBatches = 1000
	runTimeout = 10 * time.Minute
)

type store interface {
	DeleteExpiredRefreshTokens(ctx context.Context, batch int) (int64, error)
	DeleteExpiredActionTokens(ctx context.Context, batch int) (int64, error)
	DeleteOldLogs(ctx context.Context, days, batch int) (int64, error)
}

type eventLog interface {
	Error(ctx context.Context, event, msg string, attrs ...slog.Attr)
}

// Scheduler owns one goroutine, started by Start and ended by Stop.
type Scheduler struct {
	store         store
	log           eventLog
	out           *slog.Logger
	retentionDays int

	cancel context.CancelFunc
	done   chan struct{}
	start  sync.Once
	stop   sync.Once
}

// New builds a stopped scheduler.
func New(s store, log eventLog, out *slog.Logger, retentionDays int) *Scheduler {
	return &Scheduler{store: s, log: log, out: out, retentionDays: retentionDays, done: make(chan struct{})}
}

// Start runs one cleanup now and then every Interval, until Stop. Only the first call
// starts the loop.
func (s *Scheduler) Start() {
	s.start.Do(func() {
		ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec // G118: kept in s.cancel, Stop calls it
		s.cancel = cancel
		go s.loop(ctx)
	})
}

func (s *Scheduler) loop(ctx context.Context) {
	defer close(s.done)
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		s.safeRun(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// safeRun keeps a panic in one run from ending the loop or the process.
func (s *Scheduler) safeRun(parent context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			s.log.Error(parent, "scheduler.panic", "cleanup panicked",
				slog.String("panic", fmt.Sprint(rec)), slog.String("stack", string(debug.Stack())))
		}
	}()
	ctx, cancel := context.WithTimeout(parent, runTimeout)
	defer cancel()
	s.RunOnce(ctx)
}

// RunOnce runs each cleanup in batches until a batch comes back short.
func (s *Scheduler) RunOnce(ctx context.Context) {
	jobs := []struct {
		name string
		del  func(context.Context) (int64, error)
	}{
		{"refresh_tokens", func(ctx context.Context) (int64, error) {
			return s.store.DeleteExpiredRefreshTokens(ctx, BatchSize)
		}},
		{"action_tokens", func(ctx context.Context) (int64, error) {
			return s.store.DeleteExpiredActionTokens(ctx, BatchSize)
		}},
		{"system_logs", func(ctx context.Context) (int64, error) {
			return s.store.DeleteOldLogs(ctx, s.retentionDays, BatchSize)
		}},
	}
	for _, j := range jobs {
		var total int64
		for range maxBatches {
			n, err := j.del(ctx)
			if err != nil {
				s.log.Error(ctx, "scheduler.cleanup_failed", "cleanup batch failed",
					slog.String("job", j.name), slog.String("error", err.Error()))
				break
			}
			total += n
			if n < BatchSize {
				break
			}
		}
		if total > 0 {
			s.out.Info("cleanup", "job", j.name, "deleted", total)
		}
	}
}

// Stop ends the loop and waits for a run in progress, or for ctx. Every call waits, so a
// second Stop after a timed-out first one still reports whether the loop has ended.
func (s *Scheduler) Stop(ctx context.Context) error {
	s.start.Do(func() {}) // a Stop before Start leaves nothing to wait for, and no Start after it
	if s.cancel == nil {
		return nil
	}
	s.stop.Do(s.cancel)
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("scheduler: stop: %w", ctx.Err())
	}
}
