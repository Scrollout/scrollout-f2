-- name: StateHash :exec
-- The row rules show only the row with this hash. The value ends with the transaction.
SELECT set_config('f2.key', encode(@hash::bytea, 'hex'), true);

-- name: InsertSession :exec
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens)
VALUES (@id_hash, @account_issuer, @account_subject, @account_name, @tokens);

-- name: TryRenewalLock :one
-- One request at a time renews the tokens of a session, so a refresh token is used only once. This lock is not on the row,
-- so no other request waits for the identity provider. It ends with the transaction.
SELECT pg_try_advisory_xact_lock(@key::bigint);

-- name: ReadSession :one
SELECT account_issuer, account_subject, account_name, tokens,
    session_has_expired(created_at, last_used_at)::boolean AS expired,
    floor(extract(EPOCH FROM session_end_in_total(created_at) - now()))::bigint AS seconds_in_total,
    floor(extract(EPOCH FROM session_end_without_activity(last_used_at) - now()))::bigint AS seconds_without_activity
FROM session
WHERE id_hash = @id_hash;

-- name: UseSession :execrows
UPDATE session SET last_used_at = clock_timestamp() WHERE id_hash = @id_hash;

-- name: ReplaceTokens :execrows
UPDATE session SET tokens = @tokens WHERE id_hash = @id_hash;

-- name: DeleteSession :one
DELETE FROM session
WHERE id_hash = @id_hash
RETURNING account_issuer, account_subject, account_name, tokens;

-- name: DeleteExpiredSessions :many
DELETE FROM session
WHERE session_has_expired(created_at, last_used_at)
RETURNING account_issuer, account_subject, account_name;
