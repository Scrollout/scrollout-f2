-- The same steps as for `admin_ui` in deploy/chart/files/postgresql/10-databases.sql, for one test.
CREATE DATABASE test_name OWNER "admin-ui-migrate";
REVOKE ALL ON DATABASE test_name FROM PUBLIC;
GRANT CONNECT ON DATABASE test_name TO "admin-ui";
