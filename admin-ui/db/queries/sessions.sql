-- name: StateHash :exec
-- The row rules show only the row with this hash. The value ends with the transaction.
SELECT set_config('f2.key', encode(@hash::bytea, 'hex'), true);

-- name: InsertSession :exec
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens)
VALUES (@id_hash, @account_issuer, @account_subject, @account_name, @tokens);

-- name: LockSession :one
-- A second request with the same session waits here, so a refresh token is used only once.
SELECT account_issuer, account_subject, account_name, tokens,
    session_has_expired(created_at, last_used_at)::boolean AS expired
FROM session
WHERE id_hash = @id_hash
FOR UPDATE;

-- name: UseSession :exec
UPDATE session SET last_used_at = clock_timestamp() WHERE id_hash = @id_hash;

-- name: ReplaceTokens :exec
UPDATE session SET tokens = @tokens WHERE id_hash = @id_hash;

-- name: DeleteSession :one
DELETE FROM session
WHERE id_hash = @id_hash
RETURNING account_issuer, account_subject, account_name, tokens;

-- name: DeleteExpiredSessions :many
DELETE FROM session
WHERE session_has_expired(created_at, last_used_at)
RETURNING account_issuer, account_subject, account_name;
