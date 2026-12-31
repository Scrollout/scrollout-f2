package queries_test

import (
	"context"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/queries"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// Each query refuses a wrong value before PostgreSQL gets it.
func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "sender", Call: func() error { _ = queries.New(nil); return nil }},
	})
	// The database opens no connection before its first query. So an answer of the network shows a value that nobody refused.
	opened := expect.Must(database.Open(t.Context(), "postgres://127.0.0.1:1/none"))
	defer opened.Close()
	_, err := database.Ask(t.Context(), opened, func(ctx context.Context, sender *postgres.Sender) (struct{}, error) {
		q := queries.New(sender)
		zero := int64(0)
		expect.RefuseAll(t, []expect.WrongCall{
			{Function: "DomainTag", Parameter: "domain", Call: func() error { _, err := q.DomainTag(ctx, ""); return err }},
			{Function: "GetChange", Parameter: "revision_number", Call: func() error { _, err := q.GetChange(ctx, 0); return err }},
			{Function: "ListChanges", Parameter: "page_size", Call: func() error {
				_, err := q.ListChanges(ctx, queries.ListChangesParams{Domain: "a.example", Before: 1})
				return err
			}},
			{Function: "ListChanges", Parameter: "before", Call: func() error {
				_, err := q.ListChanges(ctx, queries.ListChangesParams{Domain: "a.example", PageSize: 1})
				return err
			}},
			{Function: "InsertRevision", Parameter: "content", Call: func() error { _, err := q.InsertRevision(ctx, queries.InsertRevisionParams{}); return err }},
			{Function: "InsertRevision", Parameter: "base_number", Call: func() error {
				_, err := q.InsertRevision(ctx, queries.InsertRevisionParams{BaseNumber: &zero, Content: []byte("[]")})
				return err
			}},
			{Function: "InsertChangeRecord", Parameter: "actor_subject", Call: func() error {
				_, err := q.InsertChangeRecord(ctx, queries.InsertChangeRecordParams{})
				return err
			}},
			{Function: "InsertChangeRecord", Parameter: "new_values", Call: func() error {
				_, err := q.InsertChangeRecord(ctx, queries.InsertChangeRecordParams{})
				return err
			}},
			{Function: "InsertChangeRecord", Parameter: "old_values", Call: func() error {
				_, err := q.InsertChangeRecord(ctx, queries.InsertChangeRecordParams{OldValues: []byte{}})
				return err
			}},
		})
		return struct{}{}, nil
	})
	expect.NoError(t, err)
}
