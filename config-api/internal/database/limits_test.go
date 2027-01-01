package database_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Only a fault that passes by itself permits "try again later".
func TestOnlyAMissingTableOfAllFaultsOfAQueryIsAwayForNow(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		err  error
		want bool
	}{
		"no table":     {fmt.Errorf("read: %w", &pgconn.PgError{Code: "42P01"}), true},
		"no right":     {&pgconn.PgError{Code: "42501"}, false},
		"other fault":  {errors.New("fault"), false},
		"without one ": {nil, false},
	} {
		expect.Equal(t, name, database.IsUnavailable(test.err), test.want)
	}
}

func TestAWrongAddressIsNotInTheError(t *testing.T) {
	t.Parallel()
	if _, err := database.Open(t.Context(), "postgres://user:s3cret@host:port/settings"); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("got the error %v, want one without the password", err)
	}
}
