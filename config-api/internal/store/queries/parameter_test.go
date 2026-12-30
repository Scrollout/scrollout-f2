package queries_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/queries"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Each query refuses a wrong value before PostgreSQL gets it.
func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	// The pool opens no connection before its first query. So an answer of the network shows a value that nobody refused.
	pool, err := pgxpool.New(t.Context(), "postgres://127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q, err := queries.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "pool", Call: func() error { _, err := queries.New(nil); return err }},
		{Function: "WithTx", Parameter: "tx", Call: func() error { _ = q.WithTx(nil); return nil }},
		{Function: "DomainTag", Parameter: "domain", Call: func() error { _, err := q.DomainTag(t.Context(), ""); return err }},
		{Function: "GetChange", Parameter: "revision_number", Call: func() error { _, err := q.GetChange(t.Context(), 0); return err }},
		{Function: "PublishedRevision", Parameter: "number", Call: func() error { _, err := q.PublishedRevision(t.Context(), -1); return err }},
		{Function: "ListChanges", Parameter: "page_size", Call: func() error {
			_, err := q.ListChanges(t.Context(), queries.ListChangesParams{Domain: "a.example", Before: 1})
			return err
		}},
		{Function: "ListChanges", Parameter: "before", Call: func() error {
			_, err := q.ListChanges(t.Context(), queries.ListChangesParams{Domain: "a.example", PageSize: 1})
			return err
		}},
		{Function: "StoreRefusal", Parameter: "reason", Call: func() error {
			_, err := q.StoreRefusal(t.Context(), queries.StoreRefusalParams{RevisionNumber: 1})
			return err
		}},
		{Function: "StoreFailed", Parameter: "removed", Call: func() error { _, err := q.StoreFailed(t.Context(), []int64{1, 0}); return err }},
		{Function: "StoreApplied", Parameter: "used", Call: func() error { _, err := q.StoreApplied(t.Context(), 0); return err }},
		{Function: "InsertRevision", Parameter: "content", Call: func() error { _, err := q.InsertRevision(t.Context(), queries.InsertRevisionParams{}); return err }},
		{Function: "InsertRevision", Parameter: "base_number", Call: func() error {
			_, err := q.InsertRevision(t.Context(), queries.InsertRevisionParams{BaseNumber: &zero, Content: []byte("[]")})
			return err
		}},
		{Function: "InsertChangeRecord", Parameter: "actor_subject", Call: func() error {
			_, err := q.InsertChangeRecord(t.Context(), queries.InsertChangeRecordParams{})
			return err
		}},
		{Function: "InsertChangeRecord", Parameter: "new_values", Call: func() error {
			_, err := q.InsertChangeRecord(t.Context(), queries.InsertChangeRecordParams{})
			return err
		}},
		{Function: "InsertChangeRecord", Parameter: "old_values", Call: func() error {
			_, err := q.InsertChangeRecord(t.Context(), queries.InsertChangeRecordParams{OldValues: []byte{}})
			return err
		}},
	})
}
