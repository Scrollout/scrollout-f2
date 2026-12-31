package queries

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

//go:embed published_list.sql
var publishedList embed.FS

// PublishedListRow is the list of one moment.
type PublishedListRow struct {
	Current       *int64
	NewestApplied int64
	Revisions     []int64
	Refused       []int64
}

// PublishedList gives the revisions that a mail server needs to know.
func (q *Queries) PublishedList(ctx context.Context) (PublishedListRow, error) {
	return postgres.One(ctx, q.sender, publishedList, nil, pgx.RowToStructByName[PublishedListRow])
}

//go:embed published_revision.sql
var publishedRevision embed.FS

// Revision is one published revision. The first one has no base.
type Revision struct {
	Number     int64
	BaseNumber *int64
	Content    []byte
}

// PublishedRevision gives a revision only if it is published.
func (q *Queries) PublishedRevision(ctx context.Context, number int64) (Revision, error) {
	return postgres.One(ctx, q.sender, publishedRevision, postgres.Values{"number": number}, pgx.RowToStructByName[Revision])
}
