package platform

import (
	"context"
	"math/rand/v2"
	"time"
)

// Backoff gives random waits. Their upper limit doubles after each one, up to Max.
type Backoff struct {
	First time.Duration
	Max   time.Duration

	limit time.Duration
}

// Next gives the next wait.
func (b *Backoff) Next() time.Duration {
	b.limit = min(max(b.First, 2*b.limit), b.Max)
	return rand.N(b.limit + 1) //nolint:gosec // The wait is no secret.
}

// Reset starts again with First.
func (b *Backoff) Reset() { b.limit = 0 }

// Wait returns early with the fault of the context if it ends.
func Wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
