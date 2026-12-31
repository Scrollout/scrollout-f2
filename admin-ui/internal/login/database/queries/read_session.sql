SELECT account_issuer, account_subject, account_name, tokens,
    session_has_expired(created_at, last_used_at)::boolean AS expired,
    floor(extract(EPOCH FROM session_end_in_total(created_at) - now()))::bigint AS seconds_in_total,
    floor(extract(EPOCH FROM session_end_without_activity(last_used_at) - now()))::bigint AS seconds_without_activity
FROM session
WHERE id_hash = @id_hash;
