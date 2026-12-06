package worker

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func noPanic(t *testing.T) PanicHandler {
	return func(name string, rec any, _ []byte) { t.Errorf("task %s panicked: %v", name, rec) }
}

func TestNew_RejectsAnUnsafeConfig(t *testing.T) {
	ok := Config{Concurrency: 1, QueueSize: 1, TaskTimeout: time.Second, OnPanic: func(string, any, []byte) {}}
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Concurrency = 0 },
		func(c *Config) { c.QueueSize = 0 },
		func(c *Config) { c.TaskTimeout = 0 },
		func(c *Config) { c.OnPanic = nil },
	} {
		c := ok
		mutate(&c)
		if _, err := New(c); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%+v accepted", c)
		}
	}
}

func TestPool_TaskGetsAFreshBoundedContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, err := New(Config{Concurrency: 1, QueueSize: 1, TaskTimeout: 5 * time.Second, OnPanic: noPanic(t)})
		if err != nil {
			t.Fatal(err)
		}
		var got error
		var deadline time.Duration
		p.Submit("t", func(ctx context.Context) {
			got = ctx.Err()
			d, _ := ctx.Deadline()
			deadline = time.Until(d)
		})
		if err := p.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got != nil || deadline != 5*time.Second {
			t.Fatalf("ctx err = %v, deadline in %v", got, deadline)
		}
	})
}

func TestPool_PanicGoesToTheHandlerAndTheWorkerLives(t *testing.T) {
	var (
		mu    sync.Mutex
		names []string
	)
	p, err := New(Config{Concurrency: 1, QueueSize: 4, TaskTimeout: time.Second, OnPanic: func(name string, rec any, stack []byte) {
		mu.Lock()
		defer mu.Unlock()
		if rec != "boom" || len(stack) == 0 {
			t.Errorf("rec = %v, stack %d bytes", rec, len(stack))
		}
		names = append(names, name)
	}})
	if err != nil {
		t.Fatal(err)
	}
	var ran atomic.Bool
	p.Submit("bad", func(context.Context) { panic("boom") })
	p.Submit("good", func(context.Context) { ran.Store(true) })
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "bad" || !ran.Load() {
		t.Fatalf("panics = %v, next task ran = %v", names, ran.Load())
	}
}

func TestPool_FullQueueAndClosedPoolRefuse(t *testing.T) {
	p, err := New(Config{Concurrency: 1, QueueSize: 1, TaskTimeout: time.Second, OnPanic: noPanic(t)})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	started := make(chan struct{})
	if !p.Submit("blocker", func(context.Context) { close(started); <-release }) {
		t.Fatal("first task refused")
	}
	<-started
	if !p.Submit("queued", func(context.Context) {}) {
		t.Fatal("queue slot refused")
	}
	if p.Submit("overflow", func(context.Context) {}) {
		t.Fatal("full queue accepted a task")
	}
	close(release)
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.Submit("late", func(context.Context) {}) {
		t.Fatal("closed pool accepted a task")
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("second shutdown: %v", err)
	}
}

func TestPool_ShutdownGivesUpAtItsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, err := New(Config{Concurrency: 1, QueueSize: 1, TaskTimeout: time.Hour, OnPanic: noPanic(t)})
		if err != nil {
			t.Fatal(err)
		}
		p.Submit("slow", func(ctx context.Context) { <-ctx.Done() })
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := p.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
		// The task still ends at its own timeout, and the drain with it.
		time.Sleep(time.Hour)
		synctest.Wait()
	})
}
