package database_test

import (
	"errors"
	"fmt"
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
