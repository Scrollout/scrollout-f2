-- Each attempt runs alone after state.sql. A number is the error code that PostgreSQL must give (42501: no right).
-- "SELECT *" needs the right for each column, and nothing reads the columns.
-- An allowed read must see each row of state.sql, because a table without a matching rule shows none.
-- A complete row in count() needs the right for each column too.

-- attempt: config-read | allowed | reads revision
SELECT 1 / (count(r) = 5)::int FROM revision AS r;

-- attempt: config-read | allowed | reads change_record
SELECT 1 / (count(r) = 5)::int FROM change_record AS r;

-- attempt: config-read | allowed | reads publication
SELECT 1 / (count(r) = 4)::int FROM publication AS r;

-- attempt: config-read | allowed | reads refusal
SELECT 1 / (count(r) = 2)::int FROM refusal AS r;

-- attempt: config-read | allowed | reads apply_result
SELECT 1 / (count(r) = 2)::int FROM apply_result AS r;

-- attempt: config-read | allowed | reads current_publication
SELECT 1 / (count(r) = 1)::int FROM current_publication AS r;

-- attempt: config-write | allowed | reads revisions
SELECT 1 / (count((number, base_number, content)) = 5)::int FROM revision;

-- attempt: config-write | allowed | reads the columns for the tag
SELECT 1 / (count((revision_number, domain, changed_at)) = 5)::int FROM change_record;

-- attempt: config-write | allowed | reads results
SELECT 1 / (count((revision_number, result)) = 2)::int FROM apply_result;

-- attempt: config-write | allowed | adds a revision with its change record
INSERT INTO revision (number, base_number, content) VALUES (600, 500, '[]');
INSERT INTO change_record (revision_number, actor_issuer, actor_subject, actor_name, domain, action, new_values)
VALUES (600, 'i', 's', 'n', 'b.example', 'add', '{}') RETURNING changed_at;

-- attempt: config-worker | allowed | reads the numbers of revisions
SELECT 1 / (count((number, base_number)) = 5)::int FROM revision;

-- attempt: config-worker | allowed | reads publication
SELECT 1 / (count(r) = 4)::int FROM publication AS r;

-- attempt: config-worker | allowed | reads refusal
SELECT 1 / (count(r) = 2)::int FROM refusal AS r;

-- attempt: config-worker | allowed | reads apply_result
SELECT 1 / (count(r) = 2)::int FROM apply_result AS r;

-- attempt: config-worker | allowed | reads current_publication
SELECT 1 / (count(r) = 1)::int FROM current_publication AS r;

-- attempt: config-worker | allowed | publishes and raises the number
INSERT INTO publication (revision_number) VALUES (500);
UPDATE current_publication SET number = 500;

-- attempt: config-worker | allowed | refuses a published revision
INSERT INTO refusal (revision_number, reason) VALUES (400, 'x');

-- attempt: config-worker | allowed | stores applied
INSERT INTO apply_result (revision_number, result) VALUES (400, 'applied');

-- attempt: config-worker | allowed | stores failed after a refusal
INSERT INTO apply_result (revision_number, result) VALUES (300, 'failed');

-- attempt: config-read | 42501 | deletes from revision
DELETE FROM revision;

-- attempt: config-read | 42501 | empties revision
TRUNCATE revision CASCADE;

-- attempt: config-write | 42501 | deletes from revision
DELETE FROM revision;

-- attempt: config-write | 42501 | empties revision
TRUNCATE revision CASCADE;

-- attempt: config-worker | 42501 | deletes from revision
DELETE FROM revision;

-- attempt: config-worker | 42501 | empties revision
TRUNCATE revision CASCADE;

-- attempt: config-read | 42501 | deletes from change_record
DELETE FROM change_record;

-- attempt: config-read | 42501 | empties change_record
TRUNCATE change_record CASCADE;

-- attempt: config-write | 42501 | deletes from change_record
DELETE FROM change_record;

-- attempt: config-write | 42501 | empties change_record
TRUNCATE change_record CASCADE;

-- attempt: config-worker | 42501 | deletes from change_record
DELETE FROM change_record;

-- attempt: config-worker | 42501 | empties change_record
TRUNCATE change_record CASCADE;

-- attempt: config-read | 42501 | deletes from publication
DELETE FROM publication;

-- attempt: config-read | 42501 | empties publication
TRUNCATE publication CASCADE;

-- attempt: config-write | 42501 | deletes from publication
DELETE FROM publication;

-- attempt: config-write | 42501 | empties publication
TRUNCATE publication CASCADE;

-- attempt: config-worker | 42501 | deletes from publication
DELETE FROM publication;

-- attempt: config-worker | 42501 | empties publication
TRUNCATE publication CASCADE;

-- attempt: config-read | 42501 | deletes from refusal
DELETE FROM refusal;

-- attempt: config-read | 42501 | empties refusal
TRUNCATE refusal CASCADE;

-- attempt: config-write | 42501 | deletes from refusal
DELETE FROM refusal;

-- attempt: config-write | 42501 | empties refusal
TRUNCATE refusal CASCADE;

-- attempt: config-worker | 42501 | deletes from refusal
DELETE FROM refusal;

-- attempt: config-worker | 42501 | empties refusal
TRUNCATE refusal CASCADE;

-- attempt: config-read | 42501 | deletes from apply_result
DELETE FROM apply_result;

-- attempt: config-read | 42501 | empties apply_result
TRUNCATE apply_result CASCADE;

-- attempt: config-write | 42501 | deletes from apply_result
DELETE FROM apply_result;

-- attempt: config-write | 42501 | empties apply_result
TRUNCATE apply_result CASCADE;

-- attempt: config-worker | 42501 | deletes from apply_result
DELETE FROM apply_result;

-- attempt: config-worker | 42501 | empties apply_result
TRUNCATE apply_result CASCADE;

-- attempt: config-read | 42501 | deletes from current_publication
DELETE FROM current_publication;

-- attempt: config-read | 42501 | empties current_publication
TRUNCATE current_publication CASCADE;

-- attempt: config-write | 42501 | deletes from current_publication
DELETE FROM current_publication;

-- attempt: config-write | 42501 | empties current_publication
TRUNCATE current_publication CASCADE;

-- attempt: config-worker | 42501 | deletes from current_publication
DELETE FROM current_publication;

-- attempt: config-worker | 42501 | empties current_publication
TRUNCATE current_publication CASCADE;

-- attempt: config-read | 42501 | changes revision
UPDATE revision SET content = '[1]';

-- attempt: config-write | 42501 | changes revision
UPDATE revision SET content = '[1]';

-- attempt: config-worker | 42501 | changes revision
UPDATE revision SET content = '[1]';

-- attempt: config-read | 42501 | changes change_record
UPDATE change_record SET actor_name = 'x';

-- attempt: config-write | 42501 | changes change_record
UPDATE change_record SET actor_name = 'x';

-- attempt: config-worker | 42501 | changes change_record
UPDATE change_record SET actor_name = 'x';

-- attempt: config-read | 42501 | changes publication
UPDATE publication SET revision_number = 1;

-- attempt: config-write | 42501 | changes publication
UPDATE publication SET revision_number = 1;

-- attempt: config-worker | 42501 | changes publication
UPDATE publication SET revision_number = 1;

-- attempt: config-read | 42501 | changes refusal
UPDATE refusal SET reason = 'x';

-- attempt: config-write | 42501 | changes refusal
UPDATE refusal SET reason = 'x';

-- attempt: config-worker | 42501 | changes refusal
UPDATE refusal SET reason = 'x';

-- attempt: config-read | 42501 | changes apply_result
UPDATE apply_result SET result = 'applied';

-- attempt: config-write | 42501 | changes apply_result
UPDATE apply_result SET result = 'applied';

-- attempt: config-worker | 42501 | changes apply_result
UPDATE apply_result SET result = 'applied';

-- attempt: config-read | 42501 | changes current_publication
UPDATE current_publication SET number = 100;

-- attempt: config-write | 42501 | changes current_publication
UPDATE current_publication SET number = 100;

-- attempt: config-read | 42501 | adds a revision
INSERT INTO revision (number, base_number, content) VALUES (600, 500, '[]');

-- attempt: config-worker | 42501 | adds a revision
INSERT INTO revision (number, base_number, content) VALUES (600, 500, '[]');

-- attempt: config-read | 42501 | adds a change record
INSERT INTO change_record (revision_number, actor_issuer, actor_subject, actor_name, domain, action, new_values)
VALUES (500, 'i', 's', 'n', 'b.example', 'add', '{}');

-- attempt: config-worker | 42501 | adds a change record
INSERT INTO change_record (revision_number, actor_issuer, actor_subject, actor_name, domain, action, new_values)
VALUES (500, 'i', 's', 'n', 'b.example', 'add', '{}');

-- attempt: config-write | 42501 | reads who made a change
SELECT actor_name FROM change_record;

-- attempt: config-write | 42501 | reads values of a change
SELECT new_values FROM change_record;

-- attempt: config-write | 42501 | reads the time of a result
SELECT finished_at FROM apply_result;

-- attempt: config-write | 42501 | reads publication
SELECT * FROM publication; -- noqa: AM04

-- attempt: config-write | 42501 | reads refusal
SELECT * FROM refusal; -- noqa: AM04

-- attempt: config-write | 42501 | reads current_publication
SELECT * FROM current_publication; -- noqa: AM04

-- attempt: config-write | 42501 | sets the time of a change
INSERT INTO revision (number, base_number, content) VALUES (600, 500, '[]');
INSERT INTO change_record (
    revision_number, changed_at, actor_issuer, actor_subject, actor_name, domain, action, new_values
) VALUES (600, now(), 'i', 's', 'n', 'b.example', 'add', '{}');

-- attempt: config-write | 42501 | adds a revision with a lower number
INSERT INTO revision (number, base_number, content) VALUES (450, 500, '[]');

-- attempt: config-write | 42501 | adds a change record for an old revision
INSERT INTO revision (number, base_number, content) VALUES (600, 500, '[]');
INSERT INTO change_record (revision_number, actor_issuer, actor_subject, actor_name, domain, action, new_values)
VALUES (500, 'i', 's', 'n', 'b.example', 'add', '{}');

-- attempt: config-write | 42501 | adds a second change record for an old revision
INSERT INTO change_record (revision_number, actor_issuer, actor_subject, actor_name, domain, action, new_values)
VALUES (400, 'i', 's', 'n', 'b.example', 'add', '{}');

-- attempt: config-read | 42501 | publishes
INSERT INTO publication (revision_number) VALUES (500);

-- attempt: config-read | 42501 | stores a refusal
INSERT INTO refusal (revision_number, reason) VALUES (400, 'x');

-- attempt: config-read | 42501 | stores a result
INSERT INTO apply_result (revision_number, result) VALUES (400, 'applied');

-- attempt: config-read | 42501 | adds a current number
INSERT INTO current_publication (single, number) VALUES (true, 100);

-- attempt: config-write | 42501 | publishes
INSERT INTO publication (revision_number) VALUES (500);

-- attempt: config-write | 42501 | stores a refusal
INSERT INTO refusal (revision_number, reason) VALUES (400, 'x');

-- attempt: config-write | 42501 | stores a result
INSERT INTO apply_result (revision_number, result) VALUES (400, 'applied');

-- attempt: config-write | 42501 | adds a current number
INSERT INTO current_publication (single, number) VALUES (true, 100);

-- attempt: config-worker | 42501 | reads the content of a revision
SELECT content FROM revision;

-- attempt: config-worker | 42501 | reads change records
SELECT revision_number FROM change_record;

-- attempt: config-worker | 42501 | calls the function of config-write
SELECT newest_revision();

-- attempt: config-worker | 42501 | publishes a failed revision
INSERT INTO publication (revision_number) VALUES (200);

-- attempt: config-worker | 42501 | stores failed without a refusal
INSERT INTO apply_result (revision_number, result) VALUES (400, 'failed');

-- attempt: config-worker | 42501 | stores applied for a refused revision
INSERT INTO apply_result (revision_number, result) VALUES (300, 'applied');

-- attempt: config-worker | 42501 | stores a result before the publication
INSERT INTO apply_result (revision_number, result) VALUES (500, 'applied');

-- attempt: config-worker | 42501 | refuses a revision before its publication
INSERT INTO refusal (revision_number, reason) VALUES (500, 'x');

-- attempt: config-worker | 42501 | refuses an applied revision
INSERT INTO refusal (revision_number, reason) VALUES (100, 'x');

-- attempt: config-worker | 42501 | raises the number to a revision that is not published
UPDATE current_publication SET number = 500;

-- attempt: config-worker | 42501 | adds a second current number
INSERT INTO current_publication (single, number) VALUES (true, 100);

-- attempt: config-worker | 42501 | sets the time in publication
INSERT INTO publication (revision_number, published_at) VALUES (500, now());

-- attempt: config-worker | 42501 | sets the time in refusal
INSERT INTO refusal (revision_number, reason, refused_at) VALUES (400, 'x', now());

-- attempt: config-worker | 42501 | sets the time in apply_result
INSERT INTO apply_result (revision_number, result, finished_at) VALUES (400, 'applied', now());

-- attempt: config-read | 42501 | creates a table
CREATE TABLE x (y int);

-- attempt: config-read | 42501 | reads the list of migrations
SELECT * FROM goose_db_version; -- noqa: AM04

-- attempt: config-read | 42501 | switches a rule off
ALTER TABLE revision DISABLE ROW LEVEL SECURITY;

-- attempt: config-read | 42501 | becomes the owner
SET ROLE "config-migrate";

-- attempt: config-write | 42501 | creates a table
CREATE TABLE x (y int);

-- attempt: config-write | 42501 | reads the list of migrations
SELECT * FROM goose_db_version; -- noqa: AM04

-- attempt: config-write | 42501 | switches a rule off
ALTER TABLE revision DISABLE ROW LEVEL SECURITY;

-- attempt: config-write | 42501 | becomes the owner
SET ROLE "config-migrate";

-- attempt: config-worker | 42501 | creates a table
CREATE TABLE x (y int);

-- attempt: config-worker | 42501 | reads the list of migrations
SELECT * FROM goose_db_version; -- noqa: AM04

-- attempt: config-worker | 42501 | switches a rule off
ALTER TABLE revision DISABLE ROW LEVEL SECURITY;

-- attempt: config-worker | 42501 | becomes the owner
SET ROLE "config-migrate";
