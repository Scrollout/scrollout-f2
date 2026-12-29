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
