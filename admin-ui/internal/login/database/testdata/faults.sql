-- Each fault runs alone as the superuser, while one session and one login attempt are open. So a transaction of the store fails at
-- one of its steps.

-- fault: no removal of a row
REVOKE DELETE ON session, login_attempt FROM "admin-ui";

-- fault: no new row
REVOKE INSERT ON session, login_attempt FROM "admin-ui";

-- fault: no change of a session
REVOKE UPDATE ON session FROM "admin-ui";

-- fault: no lock for a renewal
REVOKE EXECUTE ON FUNCTION pg_try_advisory_xact_lock(bigint) FROM public;

-- fault: no statement of the hash
REVOKE EXECUTE ON FUNCTION set_config(text, text, boolean) FROM public;
