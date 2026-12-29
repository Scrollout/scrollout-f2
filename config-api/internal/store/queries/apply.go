package queries

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5"
)

//go:embed publish_revisions.sql
var publishRevisions embed.FS

// PublishRevisions gives the number of new publications.
func (q *Queries) PublishRevisions(ctx context.Context) (int64, error) {
	return q.execute(ctx, publishRevisions, nil)
}

//go:embed raise_current_number.sql
var raiseCurrentNumber embed.FS

// RaiseCurrentNumber sets the current number to the newest published one.
func (q *Queries) RaiseCurrentNumber(ctx context.Context) (int64, error) {
	return q.execute(ctx, raiseCurrentNumber, nil)
}

//go:embed waiting_revisions.sql
var waitingRevisions embed.FS

// WaitingRevisions gives each published revision without a result, the oldest first.
func (q *Queries) WaitingRevisions(ctx context.Context) ([]int64, error) {
	return many(ctx, q, waitingRevisions, nil, pgx.RowTo[int64])
}

//go:embed store_refusal.sql
var storeRefusal embed.FS

// StoreRefusalParams is one refused revision.
type StoreRefusalParams struct {
	Reason         string
	RevisionNumber int64
}

// StoreRefusal keeps the first reason for a revision without a result.
func (q *Queries) StoreRefusal(ctx context.Context, refusal StoreRefusalParams) (int64, error) {
	return q.execute(ctx, storeRefusal, values{"reason": refusal.Reason, "revision_number": refusal.RevisionNumber})
}

//go:embed store_refused_bases.sql
var storeRefusedBases embed.FS

// StoreRefusedBases also refuses each waiting revision that was built from a refused one.
func (q *Queries) StoreRefusedBases(ctx context.Context) (int64, error) {
	return q.execute(ctx, storeRefusedBases, nil)
}

//go:embed store_failed.sql
var storeFailed embed.FS

// StoreFailed gives the refused revisions that failed now, because each mail server removed them.
func (q *Queries) StoreFailed(ctx context.Context, removed []int64) ([]int64, error) {
	return many(ctx, q, storeFailed, values{"removed": removed}, pgx.RowTo[int64])
}

//go:embed store_applied.sql
var storeApplied embed.FS

// StoreApplied gives the revisions that each mail server uses now, up to this number.
func (q *Queries) StoreApplied(ctx context.Context, used int64) ([]int64, error) {
	return many(ctx, q, storeApplied, values{"used": used}, pgx.RowTo[int64])
}
