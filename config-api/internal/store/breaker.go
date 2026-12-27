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

// ask sends one question to PostgreSQL through the circuit breaker.
func (s *Store) ask(question func() error) error {
	_, err := s.breaker.Execute(func() (struct{}, error) { return struct{}{}, question() })
	return err
}

// askFor is ask for a question with one answer.
func askFor[T any](s *Store, question func() (T, error)) (T, error) {
	var answer T
	err := s.ask(func() (err error) {
		answer, err = question()
		return err
	})
	return answer, err
}
