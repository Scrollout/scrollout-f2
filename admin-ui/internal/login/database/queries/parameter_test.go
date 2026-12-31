package queries_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/queries"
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
	none, hash := [32]byte{}, [32]byte{1}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "pool", Call: func() error { _, err := queries.New(nil); return err }},
		{Function: "WithTx", Parameter: "tx", Call: func() error { _ = q.WithTx(nil); return nil }},
		{Function: "StateHash", Parameter: "hash", Call: func() error { return q.StateHash(t.Context(), none) }},
		{Function: "ReadSession", Parameter: "id_hash", Call: func() error { _, err := q.ReadSession(t.Context(), none); return err }},
		{Function: "UseSession", Parameter: "id_hash", Call: func() error { _, err := q.UseSession(t.Context(), none); return err }},
		{Function: "DeleteSession", Parameter: "id_hash", Call: func() error { _, err := q.DeleteSession(t.Context(), none); return err }},
		{Function: "ReplaceTokens", Parameter: "tokens", Call: func() error {
			_, err := q.ReplaceTokens(t.Context(), queries.ReplaceTokensParams{IDHash: hash})
			return err
		}},
		{Function: "InsertSession", Parameter: "id_hash", Call: func() error { return q.InsertSession(t.Context(), queries.InsertSessionParams{}) }},
		{Function: "InsertSession", Parameter: "account_subject", Call: func() error { return q.InsertSession(t.Context(), queries.InsertSessionParams{IDHash: hash}) }},
		{Function: "TakeLoginAttempt", Parameter: "state_hash", Call: func() error { _, err := q.TakeLoginAttempt(t.Context(), none); return err }},
		{Function: "InsertLoginAttempt", Parameter: "nonce", Call: func() error {
			return q.InsertLoginAttempt(t.Context(), queries.InsertLoginAttemptParams{StateHash: hash})
		}},
		{Function: "InsertLoginAttempt", Parameter: "code_verifier", Call: func() error {
			return q.InsertLoginAttempt(t.Context(), queries.InsertLoginAttemptParams{StateHash: hash})
		}},
	})
}
