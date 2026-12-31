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
