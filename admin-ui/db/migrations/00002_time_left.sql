-- +goose Up

-- The page warns the person before the end of the session, so each limit has its own function (WCAG 2.2.1).
-- NIST SP 800-63B-4, AAL2: at most 24 hours in total, and 1 hour without activity.
-- +goose StatementBegin
CREATE FUNCTION session_end_in_total(created_at timestamptz) RETURNS timestamptz
LANGUAGE sql STABLE
RETURN created_at + interval '24 hours';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION session_end_without_activity(last_used_at timestamptz) RETURNS timestamptz
LANGUAGE sql STABLE
RETURN last_used_at + interval '1 hour';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION session_has_expired(created_at timestamptz, last_used_at timestamptz) RETURNS boolean
LANGUAGE sql STABLE
RETURN least(session_end_in_total(created_at), session_end_without_activity(last_used_at)) <= now();
-- +goose StatementEnd

-- A person can need much time for the login. WCAG 2.2.1 accepts a limit of more than 20 hours.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION login_attempt_has_expired(created_at timestamptz) RETURNS boolean
LANGUAGE sql STABLE
RETURN created_at <= now() - interval '24 hours';
-- +goose StatementEnd
