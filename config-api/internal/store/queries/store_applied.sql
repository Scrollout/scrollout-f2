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
