package queries

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

//go:embed last_changes.sql
var lastChanges embed.FS

// LastChangesRow is the last change of one domain.
type LastChangesRow struct {
	Domain         string
	RevisionNumber int64
	Result         string
}

// LastChanges gives the last change of each domain, also if it failed.
func (q *Queries) LastChanges(ctx context.Context) ([]LastChangesRow, error) {
	return postgres.Many(ctx, q.sender, lastChanges, nil, pgx.RowToStructByName[LastChangesRow])
}

//go:embed list_changes.sql
var listChanges embed.FS

// ListChangesParams selects the changes before a revision.
type ListChangesParams struct {
	Domain   string
	Before   int64
	PageSize int32
}

// ChangeRow is one change with its result.
type ChangeRow struct {
	RevisionNumber int64
	ChangedAt      pgtype.Timestamptz
	ActorIssuer    string
	ActorSubject   string
	ActorName      string
	Domain         string
	Action         string
	OldValues      []byte
	NewValues      []byte
	Result         string
	FinishedAt     pgtype.Timestamptz
	Reason         *string
}

// ListChanges gives one page of the changes of a domain, the newest first.
func (q *Queries) ListChanges(ctx context.Context, page ListChangesParams) ([]ChangeRow, error) {
	return postgres.Many(ctx, q.sender, listChanges, postgres.Values{"domain": page.Domain, "before": page.Before, "page_size": page.PageSize}, pgx.RowToStructByName[ChangeRow])
}

//go:embed get_change.sql
var getChange embed.FS

// GetChange gives the change of one revision.
func (q *Queries) GetChange(ctx context.Context, revisionNumber int64) (ChangeRow, error) {
	return postgres.One(ctx, q.sender, getChange, postgres.Values{"revision_number": revisionNumber}, pgx.RowToStructByName[ChangeRow])
}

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
