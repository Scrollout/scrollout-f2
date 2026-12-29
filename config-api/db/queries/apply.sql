-- name: PublishRevisions :execrows
-- Each revision, also one that a newer one has already replaced: smtp-access must know all bases.
INSERT INTO publication (revision_number)
SELECT r.number
FROM revision AS r
WHERE NOT EXISTS (SELECT FROM publication AS p WHERE p.revision_number = r.number)
ORDER BY r.number
ON CONFLICT DO NOTHING;

-- name: RaiseCurrentNumber :execrows
-- One conditional write: the number never becomes lower.
UPDATE current_publication
SET number = newest.number
FROM (SELECT max(p.revision_number) AS number FROM publication AS p) AS newest
WHERE newest.number > coalesce(current_publication.number, 0);

-- name: WaitingRevisions :many
SELECT p.revision_number
FROM publication AS p
WHERE NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = p.revision_number)
ORDER BY p.revision_number;

-- name: StoreRefusal :execrows
INSERT INTO refusal (revision_number, reason)
SELECT p.revision_number, @reason::text
FROM publication AS p
WHERE p.revision_number = @revision_number
    AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = p.revision_number)
ON CONFLICT DO NOTHING;

-- name: StoreRefusedBases :execrows
-- Each waiting revision that was built from a refused one, directly or through other revisions.
WITH RECURSIVE built_from_refused AS (
    SELECT f.revision_number AS number FROM refusal AS f
    UNION
    SELECT r.number FROM revision AS r INNER JOIN built_from_refused AS b ON r.base_number = b.number
)
INSERT INTO refusal (revision_number, reason)
SELECT b.number, 'baseRefused'
FROM built_from_refused AS b
INNER JOIN publication AS p ON p.revision_number = b.number
WHERE NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = b.number)
ORDER BY b.number
ON CONFLICT DO NOTHING;

-- name: StoreFailed :many
-- Only a refused revision that each mail server has removed.
INSERT INTO apply_result (revision_number, result)
SELECT f.revision_number, 'failed'
FROM refusal AS f
WHERE f.revision_number = ANY(@removed::bigint[])
    AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = f.revision_number)
ORDER BY f.revision_number
ON CONFLICT DO NOTHING
RETURNING revision_number;

-- name: StoreApplied :many
-- Each published revision up to the one that each mail server uses, if none refused it.
-- It waits for the result of each earlier refused revision: the list of config-read starts with the newest applied one,
-- so it would no longer name the earlier ones, and no mail server would confirm them.
INSERT INTO apply_result (revision_number, result)
SELECT p.revision_number, 'applied'
FROM publication AS p
WHERE p.revision_number <= @used
    AND NOT EXISTS (
        SELECT FROM refusal AS f
        WHERE f.revision_number <= p.revision_number
            AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = f.revision_number)
    )
    AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = p.revision_number)
ORDER BY p.revision_number
ON CONFLICT DO NOTHING
RETURNING revision_number;
