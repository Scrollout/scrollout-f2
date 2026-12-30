package store_test

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/storetest"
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
		expect.Equal(t, name, store.IsUnavailable(test.err), test.want)
	}
}

func TestTheLargestPageIsPermitted(t *testing.T) {
	t.Parallel()
	reader := storetest.New(t).Open(t, storetest.Reader)
	name := expect.Must(domain.ParseDomainName("a.example"))
	for size, isGood := range map[int32]bool{0: false, 1: true, store.MaxPageSize: true, store.MaxPageSize + 1: false} {
		_, err := reader.Changes(t.Context(), name, math.MaxInt64, size)
		expect.Equal(t, fmt.Sprintf("a page of %d is permitted", size), err == nil, isGood)
	}
}
