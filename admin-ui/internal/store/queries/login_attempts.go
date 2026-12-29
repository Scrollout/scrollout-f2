package queries

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5"
)

//go:embed insert_login_attempt.sql
var insertLoginAttempt embed.FS

// InsertLoginAttemptParams is a new login attempt.
type InsertLoginAttemptParams struct {
	StateHash    []byte
	Nonce        string
	CodeVerifier string
}

// InsertLoginAttempt keeps what the check of the provider's answer needs.
func (q *Queries) InsertLoginAttempt(ctx context.Context, attempt InsertLoginAttemptParams) error {
	_, err := q.execute(ctx, insertLoginAttempt, values{
		"state_hash":    attempt.StateHash,
		"nonce":         attempt.Nonce,
		"code_verifier": attempt.CodeVerifier,
	})
	return err
}

//go:embed take_login_attempt.sql
var takeLoginAttempt embed.FS

// TakeLoginAttemptRow is what the check of the provider's answer needs.
type TakeLoginAttemptRow struct {
	Nonce        string
	CodeVerifier string
}

// TakeLoginAttempt reads an attempt and deletes it.
func (q *Queries) TakeLoginAttempt(ctx context.Context, stateHash []byte) (TakeLoginAttemptRow, error) {
	return one(ctx, q, takeLoginAttempt, values{"state_hash": stateHash}, pgx.RowToStructByName[TakeLoginAttemptRow])
}

//go:embed delete_expired_login_attempts.sql
var deleteExpiredLoginAttempts embed.FS

// DeleteExpiredLoginAttempts deletes each attempt after its end.
func (q *Queries) DeleteExpiredLoginAttempts(ctx context.Context) error {
	_, err := q.execute(ctx, deleteExpiredLoginAttempts, nil)
	return err
}
