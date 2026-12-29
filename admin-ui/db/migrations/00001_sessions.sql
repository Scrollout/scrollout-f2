-- +goose Up

-- One login of one browser. The session ID is only in the cookie.
CREATE TABLE session (
    -- SHA-256 of the session ID.
    id_hash bytea PRIMARY KEY CHECK (octet_length(id_hash) = 32),
    -- `iss` and `sub` of the ID token identify the person. The name is only for display.
    account_issuer text NOT NULL,
    account_subject text NOT NULL,
    account_name text NOT NULL,
    -- Access, refresh and ID token, encrypted by the service.
    tokens bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_used_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- A login that waits for the answer of the identity provider.
CREATE TABLE login_attempt (
    -- SHA-256 of `state`.
    state_hash bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    nonce text NOT NULL,
    code_verifier text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- The time limits are only here. The row rules and the queries use them.
-- NIST SP 800-63B-4, AAL2: at most 24 hours in total, and 1 hour without activity.
-- +goose StatementBegin
CREATE FUNCTION session_has_expired(created_at timestamptz, last_used_at timestamptz) RETURNS boolean
LANGUAGE sql STABLE
RETURN created_at <= now() - interval '24 hours' OR last_used_at <= now() - interval '1 hour';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION login_attempt_has_expired(created_at timestamptz) RETURNS boolean
LANGUAGE sql STABLE
RETURN created_at <= now() - interval '10 minutes';
-- +goose StatementEnd

-- The hash that this transaction states with set_config('f2.key', ..., true). Without one, it fits no row.
-- +goose StatementBegin
CREATE FUNCTION stated_hash() RETURNS bytea
LANGUAGE sql STABLE
RETURN decode(coalesce(current_setting('f2.key', true), ''), 'hex');
-- +goose StatementEnd

-- The service cannot set `created_at`: the database clock does this.
GRANT SELECT, DELETE ON session, login_attempt TO "admin-ui";
GRANT INSERT (
    id_hash, account_issuer, account_subject, account_name, tokens, last_used_at
) ON session TO "admin-ui";
GRANT UPDATE (tokens, last_used_at) ON session TO "admin-ui";
GRANT INSERT (state_hash, nonce, code_verifier) ON login_attempt TO "admin-ui";

-- A fault in the service cannot list the sessions of other people. A login deletes the expired rows of all.
ALTER TABLE session ENABLE ROW LEVEL SECURITY;
ALTER TABLE login_attempt ENABLE ROW LEVEL SECURITY;

CREATE POLICY only_the_stated_row ON session TO "admin-ui"
USING (id_hash = stated_hash()) WITH CHECK (id_hash = stated_hash());
CREATE POLICY read_expired ON session FOR SELECT TO "admin-ui"
USING (session_has_expired(created_at, last_used_at));
CREATE POLICY delete_expired ON session FOR DELETE TO "admin-ui"
USING (session_has_expired(created_at, last_used_at));

CREATE POLICY only_the_stated_row ON login_attempt TO "admin-ui"
USING (state_hash = stated_hash()) WITH CHECK (state_hash = stated_hash());
CREATE POLICY read_expired ON login_attempt FOR SELECT TO "admin-ui"
USING (login_attempt_has_expired(created_at));
CREATE POLICY delete_expired ON login_attempt FOR DELETE TO "admin-ui"
USING (login_attempt_has_expired(created_at));
