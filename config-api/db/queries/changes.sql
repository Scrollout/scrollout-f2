-- name: LockChanges :exec
-- Only one change at a time. The lock ends with the transaction.
SELECT pg_advisory_xact_lock(1);

-- name: NewestUsableRevision :one
-- The values in use: the newest revision that has not failed. A waiting one counts.
SELECT r.number, r.content
FROM revision AS r
WHERE NOT EXISTS (
    SELECT FROM apply_result AS a WHERE a.revision_number = r.number AND a.result = 'failed'
)
ORDER BY r.number DESC
LIMIT 1;

-- name: DomainTag :one
-- The revision that last changed this domain and has not failed. 0 if there is none.
SELECT coalesce(max(c.revision_number), 0)::bigint AS tag
FROM change_record AS c
WHERE c.domain = @domain AND NOT EXISTS (
    SELECT FROM apply_result AS a WHERE a.revision_number = c.revision_number AND a.result = 'failed'
);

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
