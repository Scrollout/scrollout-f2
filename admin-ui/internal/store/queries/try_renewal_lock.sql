-- One request at a time renews the tokens of a session, so a refresh token is used only once. This lock is not on the row,
-- so no other request waits for the identity provider. It ends with the transaction.
SELECT pg_try_advisory_xact_lock(@key::bigint);
