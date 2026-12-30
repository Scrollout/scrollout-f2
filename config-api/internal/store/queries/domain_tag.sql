-- The usable revision that last changed this domain, with the rule of NewestUsableRevision. 0 if there is none.
WITH RECURSIVE not_usable AS (
    SELECT a.revision_number AS number FROM apply_result AS a WHERE a.result = 'failed'
    UNION
    SELECT r.number FROM revision AS r INNER JOIN not_usable AS n ON r.base_number = n.number
)
SELECT coalesce(max(c.revision_number), 0)::bigint AS tag
FROM change_record AS c
WHERE c.domain = @domain AND NOT EXISTS (SELECT FROM not_usable AS n WHERE n.number = c.revision_number);
