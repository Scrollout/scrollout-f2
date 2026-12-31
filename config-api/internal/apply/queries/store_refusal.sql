INSERT INTO refusal (revision_number, reason)
SELECT p.revision_number, @reason::text
FROM publication AS p
WHERE p.revision_number = @revision_number
    AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = p.revision_number)
ON CONFLICT DO NOTHING;
