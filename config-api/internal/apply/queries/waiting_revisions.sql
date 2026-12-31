SELECT p.revision_number
FROM publication AS p
WHERE NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = p.revision_number)
ORDER BY p.revision_number;
