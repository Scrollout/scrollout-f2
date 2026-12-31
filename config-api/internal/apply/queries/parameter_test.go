package queries_test

import (
	"context"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply/queries"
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
		expect.RefuseAll(t, []expect.WrongCall{
			{Function: "PublishedRevision", Parameter: "number", Call: func() error { _, err := q.PublishedRevision(ctx, -1); return err }},
			{Function: "StoreRefusal", Parameter: "reason", Call: func() error {
				_, err := q.StoreRefusal(ctx, queries.StoreRefusalParams{RevisionNumber: 1})
				return err
			}},
			{Function: "StoreFailed", Parameter: "removed", Call: func() error { _, err := q.StoreFailed(ctx, []int64{1, 0}); return err }},
			{Function: "StoreApplied", Parameter: "used", Call: func() error { _, err := q.StoreApplied(ctx, 0); return err }},
		})
		return struct{}{}, nil
	})
	expect.NoError(t, err)
}
