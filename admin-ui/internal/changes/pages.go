// Package changes has the pages of the hosted domains and of their changes. It gets all data from the settings API.
package changes

import (
	"errors"
	"log/slog"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// Parts are what the pages need.
type Parts struct {
	Logger *slog.Logger
	API    *apiclient.Client
	Pages  *page.Set
	// Fail shows the page for an error of the settings API that no form can show. It can end the session.
	Fail func(page.Visit, error)
}

func (p Parts) check() error {
	return errors.Join(
		assert.Present("Logger", p.Logger), assert.Present("API", p.API), assert.Present("Pages", p.Pages), assert.Present("Fail", p.Fail))
}

// Pages has the list, the form and the page of a change.
type Pages struct {
	logger *slog.Logger
	api    *apiclient.Client
	pages  *page.Set
	fail   func(page.Visit, error)
}

// New prepares the pages.
func New(parts Parts) (*Pages, error) {
	if err := parts.check(); err != nil {
		return nil, err
	}
	return &Pages{logger: parts.Logger, api: parts.API, pages: parts.Pages, fail: parts.Fail}, nil
}
