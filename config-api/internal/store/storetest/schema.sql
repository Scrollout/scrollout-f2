-- The same rights as for `settings` in deploy/chart/files/postgresql/10-databases.sql, for the database of one test.
DO $$
BEGIN
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO "config-read", "config-write", "config-worker"', current_database());
END
$$;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO "config-read", "config-write", "config-worker";
