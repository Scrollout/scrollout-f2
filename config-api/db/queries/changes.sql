-- name: LockChanges :exec
-- Only one change at a time. The lock ends with the transaction.
SELECT pg_advisory_xact_lock(1);

-- name: NewestUsableRevision :one
-- The values in use: the newest revision that is usable. A waiting one counts.
-- Not usable: a failed revision, and each one that was built from it, directly or through other revisions.
WITH RECURSIVE not_usable AS (
    SELECT a.revision_number AS number FROM apply_result AS a WHERE a.result = 'failed'
    UNION
    SELECT r.number FROM revision AS r INNER JOIN not_usable AS n ON r.base_number = n.number
)
SELECT r.number, r.content
FROM revision AS r
WHERE NOT EXISTS (SELECT FROM not_usable AS n WHERE n.number = r.number)
ORDER BY r.number DESC
LIMIT 1;

-- name: DomainTag :one
-- The usable revision that last changed this domain, with the rule of NewestUsableRevision. 0 if there is none.
WITH RECURSIVE not_usable AS (
    SELECT a.revision_number AS number FROM apply_result AS a WHERE a.result = 'failed'
    UNION
    SELECT r.number FROM revision AS r INNER JOIN not_usable AS n ON r.base_number = n.number
)
SELECT coalesce(max(c.revision_number), 0)::bigint AS tag
FROM change_record AS c
WHERE c.domain = @domain AND NOT EXISTS (SELECT FROM not_usable AS n WHERE n.number = c.revision_number);

-- name: InsertRevision :one
INSERT INTO revision (number, base_number, content)
SELECT
    greatest((extract(EPOCH FROM clock_timestamp()) * 1000000)::bigint, coalesce(max(r.number), 0) + 1),
    sqlc.narg(base_number)::bigint,
    @content::jsonb
FROM revision AS r
RETURNING number;

-- name: InsertChangeRecord :one
INSERT INTO change_record (
    revision_number, actor_issuer, actor_subject, actor_name, domain, action, old_values, new_values
) VALUES (
    @revision_number, @actor_issuer, @actor_subject, @actor_name, @domain, @action, @old_values, @new_values
)
RETURNING changed_at;
