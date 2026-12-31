-- The last change of each domain, also if it failed.
SELECT DISTINCT ON (c.domain) c.domain, c.revision_number, coalesce(a.result, 'waiting')::text AS result
FROM change_record AS c
LEFT JOIN apply_result AS a USING (revision_number)
ORDER BY c.domain ASC, c.revision_number DESC;
