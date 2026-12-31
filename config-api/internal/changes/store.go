package changes

import (
	"context"
	"errors"
	"fmt"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/queries"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// Faults that the caller can correct, together with database.ErrNotFound. Each other error is internal.
var (
	ErrDomainExists  = errors.New("the domain exists")
	ErrDomainChanged = errors.New("another person changed the domain")
)

// Store keeps the hosted domains and the record of each change.
type Store struct {
	database *database.Database
}

// NewStore uses the login of the database. It decides which functions work.
func NewStore(opened *database.Database) (*Store, error) {
	if err := assert.Present("opened", opened); err != nil {
		return nil, err
	}
	return &Store{opened}, nil
}

// base is the revision with the values in use. Before the first change, its number is 0.
type base struct {
	number   settings.RevisionNumber
	settings settings.Settings
}

func readBase(ctx context.Context, q *queries.Queries) (base, error) {
	row, err := q.NewestUsableRevision(ctx)
	if database.HasNoRow(err) {
		return base{}, nil
	}
	if err != nil {
		return base{}, fmt.Errorf("read the values in use: %w", err)
	}
	inUse, err := decodeSettings(row.Content)
	if err != nil {
		return base{}, fmt.Errorf("revision %d: %w", row.Number, err)
	}
	return base{settings.RevisionNumber(row.Number), inUse}, nil
}
