package changes

import (
	"net/url"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestThePageSizeHasLimits(t *testing.T) {
	t.Parallel()
	for size, isGood := range map[string]bool{"0": false, "1": true, "100": true, "101": false, "x": false, "": false} {
		_, detail := readChangeQuery(url.Values{"domain": {"a.example"}, "pageSize": {size}}.Encode())
		expect.Equal(t, "page size "+size+" is permitted", detail == "", isGood)
	}
}
