-- Each attempt runs alone after state.sql, as `admin-ui`.
-- A number is the error code that PostgreSQL must give (42501: no right, or a row rule).
-- `1 / (…)::int` checks a number of rows: a wrong one divides by zero (22012).
-- "SELECT *" needs the right for each column, and nothing reads the columns.

-- attempt: allowed | reads its own session with all columns
SELECT set_config('f2.key', repeat('01', 32), true);
SELECT id_hash, account_issuer, account_subject, account_name, tokens, created_at, last_used_at FROM session;
SELECT 1 / (count(*) FILTER (WHERE account_subject IN ('1', '3', '4')) = 3 AND count(*) = 3)::int FROM session;

-- attempt: allowed | without a hash, sees only expired sessions
SELECT 1 / (count(*) FILTER (WHERE account_subject IN ('3', '4')) = 2 AND count(*) = 2)::int FROM session;

-- attempt: allowed | with an unknown hash, sees only expired sessions
SELECT set_config('f2.key', repeat('09', 32), true);
SELECT 1 / (count(*) = 2)::int FROM session;

-- attempt: allowed | locks its own session
SELECT set_config('f2.key', repeat('01', 32), true);
SELECT 1 FROM session WHERE id_hash = decode(repeat('01', 32), 'hex') FOR UPDATE;

-- attempt: allowed | adds its own session
SELECT set_config('f2.key', repeat('05', 32), true);
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens)
VALUES (decode(repeat('05', 32), 'hex'), 'i', 's', 'n', '\x00');
SELECT 1 / (count(*) = 3)::int FROM session;

-- attempt: 42501 | adds a session without a hash
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens)
VALUES (decode(repeat('05', 32), 'hex'), 'i', 's', 'n', '\x00');

-- attempt: 42501 | adds a session with another hash
SELECT set_config('f2.key', repeat('06', 32), true);
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens)
VALUES (decode(repeat('05', 32), 'hex'), 'i', 's', 'n', '\x00');

-- attempt: 42501 | sets the start of a session
SELECT set_config('f2.key', repeat('05', 32), true);
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens, created_at)
VALUES (decode(repeat('05', 32), 'hex'), 'i', 's', 'n', '\x00', now() + interval '1 day');

-- attempt: 23514 | adds a session with a short hash
SELECT set_config('f2.key', '05', true);
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens)
VALUES ('\x05', 'i', 's', 'n', '\x00');

-- attempt: allowed | changes tokens and last use, only of its own session
SELECT set_config('f2.key', repeat('01', 32), true);
WITH changed AS (UPDATE session SET tokens = '\x01', last_used_at = now() RETURNING account_subject)
SELECT 1 / (count(*) = 1 AND min(account_subject) = '1')::int FROM changed;

-- attempt: allowed | without a hash, changes no session
WITH changed AS (UPDATE session SET last_used_at = now() RETURNING account_subject)
SELECT 1 / (count(*) = 0)::int FROM changed;

-- attempt: 42501 | changes the hash of a session
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE session SET id_hash = decode(repeat('05', 32), 'hex');

-- attempt: 42501 | changes the issuer of a session
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE session SET account_issuer = 'x';

-- attempt: 42501 | changes the account of a session
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE session SET account_subject = '2';

-- attempt: 42501 | changes the name of a session
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE session SET account_name = 'x';

-- attempt: 42501 | changes the start of a session
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE session SET created_at = now();

-- attempt: allowed | deletes only its own session and expired ones
SELECT set_config('f2.key', repeat('01', 32), true);
WITH gone AS (DELETE FROM session RETURNING account_subject)
SELECT 1 / (count(*) FILTER (WHERE account_subject IN ('1', '3', '4')) = 3 AND count(*) = 3)::int FROM gone;

-- attempt: allowed | without a hash, deletes only expired sessions
WITH gone AS (DELETE FROM session RETURNING account_subject)
SELECT 1 / (count(*) FILTER (WHERE account_subject IN ('3', '4')) = 2 AND count(*) = 2)::int FROM gone;

-- attempt: 42501 | empties the sessions
TRUNCATE session;

-- attempt: allowed | reads its own login attempt with all columns
SELECT set_config('f2.key', repeat('01', 32), true);
SELECT state_hash, nonce, code_verifier, created_at FROM login_attempt;
SELECT 1 / (count(*) = 2)::int FROM login_attempt;

-- attempt: allowed | without a hash, sees only expired login attempts
SELECT 1 / (count(*) = 1 AND min(state_hash) = decode(repeat('03', 32), 'hex'))::int FROM login_attempt;

-- attempt: allowed | adds its own login attempt
SELECT set_config('f2.key', repeat('05', 32), true);
INSERT INTO login_attempt (state_hash, nonce, code_verifier) VALUES (decode(repeat('05', 32), 'hex'), 'n', 'v');

-- attempt: 42501 | adds a login attempt without a hash
INSERT INTO login_attempt (state_hash, nonce, code_verifier) VALUES (decode(repeat('05', 32), 'hex'), 'n', 'v');

-- attempt: 42501 | adds a login attempt with another hash
SELECT set_config('f2.key', repeat('06', 32), true);
INSERT INTO login_attempt (state_hash, nonce, code_verifier) VALUES (decode(repeat('05', 32), 'hex'), 'n', 'v');

-- attempt: 42501 | sets the time of a login attempt
SELECT set_config('f2.key', repeat('05', 32), true);
INSERT INTO login_attempt (state_hash, nonce, code_verifier, created_at)
VALUES (decode(repeat('05', 32), 'hex'), 'n', 'v', now() + interval '1 day');

-- attempt: 23514 | adds a login attempt with a short hash
SELECT set_config('f2.key', '05', true);
INSERT INTO login_attempt (state_hash, nonce, code_verifier) VALUES ('\x05', 'n', 'v');

-- attempt: 42501 | changes the hash of a login attempt
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE login_attempt SET state_hash = decode(repeat('05', 32), 'hex');

-- attempt: 42501 | changes the nonce of a login attempt
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE login_attempt SET nonce = 'x';

-- attempt: 42501 | changes the verifier of a login attempt
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE login_attempt SET code_verifier = 'x';

-- attempt: 42501 | changes the time of a login attempt
SELECT set_config('f2.key', repeat('01', 32), true);
UPDATE login_attempt SET created_at = now();

-- attempt: allowed | deletes only its own login attempt and expired ones
SELECT set_config('f2.key', repeat('01', 32), true);
WITH gone AS (DELETE FROM login_attempt RETURNING state_hash)
SELECT 1 / (count(*) = 2)::int FROM gone;

-- attempt: allowed | without a hash, deletes only expired login attempts
WITH gone AS (DELETE FROM login_attempt RETURNING state_hash)
SELECT 1 / (count(*) = 1)::int FROM gone;

-- attempt: 42501 | empties the login attempts
TRUNCATE login_attempt;

-- attempt: 42501 | turns the row rules off
ALTER TABLE session DISABLE ROW LEVEL SECURITY;

-- attempt: 42501 | creates a table
CREATE TABLE other (id int);

-- attempt: 42501 | reads the list of migrations
SELECT * FROM goose_db_version; -- noqa: AM04
