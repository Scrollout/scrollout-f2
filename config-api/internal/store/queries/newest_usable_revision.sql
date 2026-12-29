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
