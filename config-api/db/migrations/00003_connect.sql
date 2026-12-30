-- +goose Up

-- The database starts closed. Each role gets only the right to connect and to find the tables by name.
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO "config-read", "config-write", "config-worker"', current_database());
END
$$;
-- +goose StatementEnd
GRANT USAGE ON SCHEMA public TO "config-read", "config-write", "config-worker";
