package store

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sony/gobreaker/v2"
)

// newBreaker gives the circuit breaker of the store. While PostgreSQL is away, each request then gets its answer at once,
// not after the time limit of a connection. An answer such as "not found" is no failure,
// and a fault of the caller is none either.
func newBreaker() *gobreaker.CircuitBreaker[struct{}] {
	return gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
		Name:         "PostgreSQL",
		Timeout:      5 * time.Second,
		ReadyToTrip:  func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
		IsExcluded:   func(err error) bool { return errors.Is(err, context.Canceled) },
		IsSuccessful: func(err error) bool { return !isAway(err) },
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

// callerError is an error of the function that uses a session, e.g. from the identity provider. PostgreSQL did answer.
type callerError struct{ error }

func (e callerError) Unwrap() error { return e.error }

// isAway says that PostgreSQL does not answer, or cannot answer now.
func isAway(err error) bool {
	if _, found := errors.AsType[callerError](err); found {
		return false
	}
	if _, found := errors.AsType[*pgconn.ConnectError](err); found || pgconn.Timeout(err) {
		return true
	}
	if fault, found := errors.AsType[*pgconn.PgError](err); found {
		// Classes of PostgreSQL: connection, resources, stopped by the operator.
		return slices.Contains([]string{"08", "53", "57"}, fault.Code[:2])
	}
	_, found := errors.AsType[net.Error](err)
	return found || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
