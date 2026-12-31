DELETE FROM session
WHERE id_hash = @id_hash
RETURNING account_issuer, account_subject, account_name, tokens;
