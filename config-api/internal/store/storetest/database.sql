-- The same steps as for `settings` in deploy/chart/files/postgresql/10-databases.sql, for one test.
CREATE DATABASE test_name OWNER "config-migrate";
REVOKE ALL ON DATABASE test_name FROM PUBLIC;
GRANT CONNECT ON DATABASE test_name TO "config-read", "config-write", "config-worker";
