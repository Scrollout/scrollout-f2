-- name: InsertLoginAttempt :exec
INSERT INTO login_attempt (state_hash, nonce, code_verifier) VALUES (@state_hash, @nonce, @code_verifier);

-- name: TakeLoginAttempt :one
-- An attempt is for one use, so the read deletes it.
DELETE FROM login_attempt
WHERE state_hash = @state_hash AND NOT login_attempt_has_expired(created_at)
RETURNING nonce, code_verifier;

-- name: DeleteExpiredLoginAttempts :exec
DELETE FROM login_attempt WHERE login_attempt_has_expired(created_at);
