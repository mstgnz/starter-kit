package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrLimited matches every Exceeded with errors.Is.
var ErrLimited = errors.New("rate limited")

// Exceeded is returned when a limit is hit; RetryAfter goes into the Retry-After header.
type Exceeded struct {
	Name       string
	RetryAfter time.Duration
}

func (e *Exceeded) Error() string { return fmt.Sprintf("rate limit %s exceeded", e.Name) }

// Is makes errors.Is(err, ErrLimited) true for an Exceeded.
func (e *Exceeded) Is(target error) bool { return target == ErrLimited }

// Limiter applies named limits from one table, so every limit of the service is read in
// one place.
type Limiter struct {
	store  Store
	limits map[string]Limit
}

// ErrUnknownLimit is a Check for a name the table does not hold: a programmer error.
var ErrUnknownLimit = errors.New("unknown rate limit")

// NewLimiter checks every limit has a positive burst and window.
func NewLimiter(store Store, limits map[string]Limit) (*Limiter, error) {
	for name, l := range limits {
		if l.Burst <= 0 || l.Per <= 0 {
			return nil, fmt.Errorf("rate limit %s: burst and window must be positive", name)
		}
	}
	return &Limiter{store: store, limits: limits}, nil
}

// Check counts one event under name for key. It returns *Exceeded when the limit is hit,
// ErrUnknownLimit for a name not in the table, or the store's own error.
func (l *Limiter) Check(ctx context.Context, name, key string) error {
	lim, ok := l.limits[name]
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownLimit, name)
	}
	allowed, wait, err := l.store.Allow(ctx, name+":"+key, lim)
	if err != nil {
		return fmt.Errorf("rate limit %s: %w", name, err)
	}
	if !allowed {
		return &Exceeded{Name: name, RetryAfter: wait}
	}
	return nil
}
