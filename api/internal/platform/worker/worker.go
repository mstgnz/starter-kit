// Package worker runs background tasks on a bounded pool: bounded concurrency, a bounded
// queue, a fresh context with a timeout per task, a panic handler, and a drain on
// shutdown (security.md §16).
package worker

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"
)

// Task is one unit of background work. Its context is not the request's: it is a fresh
// context bounded by the pool's task timeout.
type Task func(ctx context.Context)

// PanicHandler receives a recovered panic with its stack.
type PanicHandler func(name string, recovered any, stack []byte)

// Config sizes a pool.
type Config struct {
	Concurrency int
	QueueSize   int
	TaskTimeout time.Duration
	OnPanic     PanicHandler
}

// Pool is a fixed set of goroutines reading one bounded queue.
type Pool struct {
	cfg   Config
	queue chan job
	wg    sync.WaitGroup

	mu     sync.RWMutex // guards closed against a Submit racing Shutdown
	closed bool
	once   sync.Once
}

type job struct {
	name string
	task Task
}

// ErrInvalidConfig is returned by New for a non-positive size or timeout, or no panic
// handler: a recovered panic nobody logs is invisible.
var ErrInvalidConfig = errors.New("worker: invalid config")

// New starts the pool's goroutines.
func New(cfg Config) (*Pool, error) {
	if cfg.Concurrency <= 0 || cfg.QueueSize <= 0 || cfg.TaskTimeout <= 0 || cfg.OnPanic == nil {
		return nil, fmt.Errorf("%w: %+v", ErrInvalidConfig, cfg)
	}
	p := &Pool{cfg: cfg, queue: make(chan job, cfg.QueueSize)}
	for range cfg.Concurrency {
		p.wg.Go(p.run)
	}
	return p, nil
}

// Submit queues a task. It returns false when the queue is full or the pool is shutting
// down; the caller logs that as a dropped task, never ignores it.
func (p *Pool) Submit(name string, t Task) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return false
	}
	select {
	case p.queue <- job{name: name, task: t}:
		return true
	default:
		return false
	}
}

// Shutdown stops accepting tasks and waits for the queued and running ones, or for ctx.
func (p *Pool) Shutdown(ctx context.Context) error {
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		close(p.queue)
		p.mu.Unlock()
	})
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("worker: drain: %w", ctx.Err())
	}
}

func (p *Pool) run() {
	for j := range p.queue {
		p.exec(j)
	}
}

func (p *Pool) exec(j job) {
	ctx, cancel := context.WithTimeout(context.Background(), p.cfg.TaskTimeout)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			p.cfg.OnPanic(j.name, rec, debug.Stack())
		}
	}()
	j.task(ctx)
}
