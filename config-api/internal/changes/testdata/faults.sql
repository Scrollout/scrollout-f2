-- Each fault runs alone as the superuser, after the first change of a.example. So a transaction of the store fails at one of its steps.

-- fault: no lock
REVOKE EXECUTE ON FUNCTION pg_advisory_xact_lock(bigint) FROM public;

-- fault: no read of the revisions
REVOKE SELECT ON revision FROM "config-read", "config-write";

-- fault: no read of the change records
REVOKE SELECT ON change_record FROM "config-read", "config-write";

-- fault: no new revision
REVOKE INSERT ON revision FROM "config-write";

-- fault: no new change record
REVOKE INSERT ON change_record FROM "config-write";

-- fault: a revision of another form
UPDATE revision SET content = '[1]'::jsonb;

-- fault: a revision without a next hop
UPDATE revision SET content = '[{"domain": "a.example", "spamLevel": 5}]'::jsonb;

-- fault: a change record of another form
UPDATE change_record SET new_values = '1'::jsonb;

-- fault: a change record without a next hop
UPDATE change_record SET new_values = '{"spamLevel": 5}'::jsonb;

-- fault: a lost change record
DELETE FROM change_record;
