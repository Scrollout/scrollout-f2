-- Runs only at the first start of PostgreSQL. A later feature that needs a new database brings its own step.
-- No role has a password: each one logs in with a client certificate.
\set ON_ERROR_STOP on

CREATE ROLE "config-read" LOGIN;
CREATE ROLE "config-write" LOGIN;
CREATE ROLE "config-worker" LOGIN;
CREATE ROLE "config-migrate" LOGIN;
CREATE ROLE "admin-ui" LOGIN;
CREATE ROLE "admin-ui-migrate" LOGIN;
CREATE ROLE "keycloak" LOGIN;

CREATE DATABASE settings OWNER "config-migrate";
CREATE DATABASE admin_ui OWNER "admin-ui-migrate";
CREATE DATABASE keycloak OWNER "keycloak";

-- By default, each role can connect to each database.
REVOKE ALL ON DATABASE postgres, template1, settings, admin_ui, keycloak FROM PUBLIC;
GRANT CONNECT ON DATABASE settings TO "config-read", "config-write", "config-worker";
GRANT CONNECT ON DATABASE admin_ui TO "admin-ui";

-- The migrations give each role its rights on the tables.
\connect settings
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO "config-read", "config-write", "config-worker";
\connect admin_ui
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO "admin-ui";
\connect keycloak
REVOKE ALL ON SCHEMA public FROM PUBLIC;
