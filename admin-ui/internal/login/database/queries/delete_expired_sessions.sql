DELETE FROM session
WHERE session_has_expired(created_at, last_used_at)
RETURNING account_issuer, account_subject, account_name;
