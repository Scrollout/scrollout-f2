package database

import (
	"errors"

	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// callerError is an error of the function that uses a session, e.g. from the identity provider. PostgreSQL did answer.
type callerError struct{ error }

func (e callerError) Unwrap() error { return e.error }

// isAway says that PostgreSQL does not answer, or cannot answer now. A fault of the caller is none.
func isAway(err error) bool {
	_, isOfCaller := errors.AsType[callerError](err)
	return !isOfCaller && postgres.IsAway(err)
}
