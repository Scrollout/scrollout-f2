package queries

import (
	"context"
	"crypto/sha256"
	"embed"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

//go:embed state_hash.sql
var stateHash embed.FS

// StateHash states the hash of the row that the transaction can see.
func (q *Queries) StateHash(ctx context.Context, hash [sha256.Size]byte) error {
	_, err := q.sender.Execute(ctx, stateHash, postgres.Values{"hash": hash[:]})
	return err
}

//go:embed insert_session.sql
var insertSession embed.FS

// InsertSessionParams is a new session. Its tokens are encrypted.
type InsertSessionParams struct {
	IDHash         [sha256.Size]byte
	AccountIssuer  string
	AccountSubject string
	AccountName    string
	Tokens         []byte
}

// InsertSession keeps a new session.
func (q *Queries) InsertSession(ctx context.Context, session InsertSessionParams) error {
	_, err := q.sender.Execute(ctx, insertSession, postgres.Values{
		"id_hash":         session.IDHash[:],
		"account_issuer":  session.AccountIssuer,
		"account_subject": session.AccountSubject,
		"account_name":    session.AccountName,
		"tokens":          session.Tokens,
	})
	return err
}

//go:embed try_renewal_lock.sql
var tryRenewalLock embed.FS

// TryRenewalLock reports if this transaction has the lock now. It does not wait.
func (q *Queries) TryRenewalLock(ctx context.Context, key int64) (bool, error) {
	return postgres.One(ctx, q.sender, tryRenewalLock, postgres.Values{"key": key}, pgx.RowTo[bool])
}

//go:embed read_session.sql
var readSession embed.FS

// ReadSessionRow is a session. Its tokens are encrypted.
type ReadSessionRow struct {
	AccountIssuer          string
	AccountSubject         string
	AccountName            string
	Tokens                 []byte
	Expired                bool
	SecondsInTotal         int64
	SecondsWithoutActivity int64
}

// ReadSession gives a session with the time until its limits.
func (q *Queries) ReadSession(ctx context.Context, idHash [sha256.Size]byte) (ReadSessionRow, error) {
	return postgres.One(ctx, q.sender, readSession, postgres.Values{"id_hash": idHash[:]}, pgx.RowToStructByName[ReadSessionRow])
}

//go:embed use_session.sql
var useSession embed.FS

// UseSession records the time of the last use.
func (q *Queries) UseSession(ctx context.Context, idHash [sha256.Size]byte) (int64, error) {
	return q.sender.Execute(ctx, useSession, postgres.Values{"id_hash": idHash[:]})
}

//go:embed replace_tokens.sql
var replaceTokens embed.FS

// ReplaceTokensParams is a session with its new, encrypted tokens.
type ReplaceTokensParams struct {
	Tokens []byte
	IDHash [sha256.Size]byte
}

// ReplaceTokens keeps the renewed tokens of a session.
func (q *Queries) ReplaceTokens(ctx context.Context, session ReplaceTokensParams) (int64, error) {
	return q.sender.Execute(ctx, replaceTokens, postgres.Values{"tokens": session.Tokens, "id_hash": session.IDHash[:]})
}

//go:embed delete_session.sql
var deleteSession embed.FS

// DeleteSessionRow is the last content of a session.
type DeleteSessionRow struct {
	AccountIssuer  string
	AccountSubject string
	AccountName    string
	Tokens         []byte
}

// DeleteSession deletes a session and gives its last content.
func (q *Queries) DeleteSession(ctx context.Context, idHash [sha256.Size]byte) (DeleteSessionRow, error) {
	return postgres.One(ctx, q.sender, deleteSession, postgres.Values{"id_hash": idHash[:]}, pgx.RowToStructByName[DeleteSessionRow])
}

//go:embed delete_expired_sessions.sql
var deleteExpiredSessions embed.FS

// DeleteExpiredSessionsRow is the person of a deleted session.
type DeleteExpiredSessionsRow struct {
	AccountIssuer  string
	AccountSubject string
	AccountName    string
}

// DeleteExpiredSessions gives the person of each session that it deletes.
func (q *Queries) DeleteExpiredSessions(ctx context.Context) ([]DeleteExpiredSessionsRow, error) {
	return postgres.Many(ctx, q.sender, deleteExpiredSessions, nil, pgx.RowToStructByName[DeleteExpiredSessionsRow])
}
