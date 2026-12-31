package changes_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestTheLargestPageIsPermitted(t *testing.T) {
	t.Parallel()
	reader := newSystem(t).reader
	name := expect.Must(settings.ParseDomainName("a.example"))
	for size, isGood := range map[int32]bool{0: false, 1: true, changes.MaxPageSize: true, changes.MaxPageSize + 1: false} {
		_, err := reader.Changes(t.Context(), name, math.MaxInt64, size)
		expect.Equal(t, fmt.Sprintf("a page of %d is permitted", size), err == nil, isGood)
	}
}
