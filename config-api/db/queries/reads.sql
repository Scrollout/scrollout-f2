-- name: LastChanges :many
-- The last change of each domain, also if it failed.
SELECT DISTINCT ON (c.domain) c.domain, c.revision_number, coalesce(a.result, 'waiting')::text AS result
FROM change_record AS c
LEFT JOIN apply_result AS a USING (revision_number)
ORDER BY c.domain, c.revision_number DESC;

-- name: ListChanges :many
SELECT
    c.revision_number, c.changed_at, c.actor_issuer, c.actor_subject, c.actor_name, c.domain, c.action,
    c.old_values, c.new_values, coalesce(a.result, 'waiting')::text AS result, a.finished_at, f.reason
FROM change_record AS c
LEFT JOIN apply_result AS a USING (revision_number)
LEFT JOIN refusal AS f USING (revision_number)
WHERE c.domain = @domain AND c.revision_number < @before
ORDER BY c.revision_number DESC
LIMIT @page_size;

-- name: GetChange :one
SELECT
    c.revision_number, c.changed_at, c.actor_issuer, c.actor_subject, c.actor_name, c.domain, c.action,
    c.old_values, c.new_values, coalesce(a.result, 'waiting')::text AS result, a.finished_at, f.reason
FROM change_record AS c
LEFT JOIN apply_result AS a USING (revision_number)
LEFT JOIN refusal AS f USING (revision_number)
WHERE c.revision_number = @revision_number;

-- name: PublishedList :one
-- One statement, so number and list are from the same moment.
WITH newest_applied AS (
    SELECT max(a.revision_number) AS number FROM apply_result AS a WHERE a.result = 'applied'
), listed AS (
    SELECT p.revision_number, f.revision_number IS NOT NULL AS refused
    FROM publication AS p
    LEFT JOIN refusal AS f USING (revision_number)
    WHERE p.revision_number >= coalesce((SELECT n.number FROM newest_applied AS n), 0)
)
SELECT
    c.number AS current,
    coalesce((SELECT n.number FROM newest_applied AS n), 0)::bigint AS newest_applied,
    ARRAY(SELECT l.revision_number FROM listed AS l ORDER BY l.revision_number)::bigint[] AS revisions,
    ARRAY(SELECT l.revision_number FROM listed AS l WHERE l.refused ORDER BY l.revision_number)::bigint[] AS refused
FROM current_publication AS c;

-- name: PublishedRevision :one
SELECT r.number, r.base_number, r.content
FROM revision AS r
INNER JOIN publication AS p ON p.revision_number = r.number
WHERE r.number = @number;
