-- +goose Up

-- The database starts closed. The service gets only the right to connect and to find the tables by name.
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO "admin-ui"', current_database());
END
$$;
-- +goose StatementEnd
GRANT USAGE ON SCHEMA public TO "admin-ui";
