package store

import (
	"context"
	"errors"
	"time"

	"github.com/sony/gobreaker/v2"
)

// newBreaker gives the circuit breaker of the store. While PostgreSQL is away, each request then gets its answer at once,
// not after the time limit of a connection. An answer such as "not found" is no failure.
func newBreaker() *gobreaker.CircuitBreaker[struct{}] {
	return gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
		Name:         "PostgreSQL",
		Timeout:      5 * time.Second,
		ReadyToTrip:  func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
		IsExcluded:   func(err error) bool { return errors.Is(err, context.Canceled) },
		IsSuccessful: func(err error) bool { return !IsUnavailable(err) },
	})
}

// askTime is the limit for one question. PostgreSQL has its own limit, but applies it only while it still answers.
// After this time, the driver closes the connection, and the next question gets a new one.
const askTime = 5 * time.Second

// ask sends one question to PostgreSQL through the circuit breaker. The question must use the given context.
func (s *Store) ask(ctx context.Context, question func(context.Context) error) error {
	_, err := s.breaker.Execute(func() (struct{}, error) {
		limited, cancel := context.WithTimeout(ctx, askTime)
		defer cancel()
		return struct{}{}, question(limited)
	})
	return err
}

// askFor is ask for a question with one answer.
func askFor[T any](ctx context.Context, s *Store, question func(context.Context) (T, error)) (T, error) {
	var answer T
	err := s.ask(ctx, func(ctx context.Context) (err error) {
		answer, err = question(ctx)
		return err
	})
	return answer, err
}
