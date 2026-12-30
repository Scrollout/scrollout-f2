-- Only a refused revision that each mail server has removed.
INSERT INTO apply_result (revision_number, result)
SELECT f.revision_number, 'failed'
FROM refusal AS f
WHERE f.revision_number = ANY(@removed::bigint[])
    AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = f.revision_number)
ORDER BY f.revision_number
ON CONFLICT DO NOTHING
RETURNING revision_number;
