package queries

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

//go:embed lock_changes.sql
var lockChanges embed.FS

// LockChanges waits until no other change runs. The lock ends with the transaction.
func (q *Queries) LockChanges(ctx context.Context) error {
	_, err := q.execute(ctx, lockChanges, nil)
	return err
}

//go:embed newest_usable_revision.sql
var newestUsableRevision embed.FS

// NewestUsableRevisionRow is the revision with the values in use.
type NewestUsableRevisionRow struct {
	Number  int64
	Content []byte
}

// NewestUsableRevision gives the values in use.
func (q *Queries) NewestUsableRevision(ctx context.Context) (NewestUsableRevisionRow, error) {
	return one(ctx, q, newestUsableRevision, nil, pgx.RowToStructByName[NewestUsableRevisionRow])
}

//go:embed domain_tag.sql
var domainTag embed.FS

// DomainTag gives the usable revision that last changed this domain, or 0.
func (q *Queries) DomainTag(ctx context.Context, domain string) (int64, error) {
	return one(ctx, q, domainTag, values{"domain": domain}, pgx.RowTo[int64])
}

//go:embed insert_revision.sql
var insertRevision embed.FS

// InsertRevisionParams is a new revision. The first one has no base.
type InsertRevisionParams struct {
	BaseNumber *int64
	Content    []byte
}

// InsertRevision gives the number of the new revision.
func (q *Queries) InsertRevision(ctx context.Context, revision InsertRevisionParams) (int64, error) {
	return one(ctx, q, insertRevision, values{"base_number": revision.BaseNumber, "content": revision.Content}, pgx.RowTo[int64])
}

//go:embed insert_change_record.sql
var insertChangeRecord embed.FS

// InsertChangeRecordParams says who changed what.
type InsertChangeRecordParams struct {
	RevisionNumber int64
	ActorIssuer    string
	ActorSubject   string
	ActorName      string
	Domain         string
	Action         string
	OldValues      []byte
	NewValues      []byte
}

// InsertChangeRecord gives the time of the change.
func (q *Queries) InsertChangeRecord(ctx context.Context, record InsertChangeRecordParams) (pgtype.Timestamptz, error) {
	return one(ctx, q, insertChangeRecord, values{
		"revision_number": record.RevisionNumber,
		"actor_issuer":    record.ActorIssuer,
		"actor_subject":   record.ActorSubject,
		"actor_name":      record.ActorName,
		"domain":          record.Domain,
		"action":          record.Action,
		"old_values":      record.OldValues,
		"new_values":      record.NewValues,
	}, pgx.RowTo[pgtype.Timestamptz])
}
