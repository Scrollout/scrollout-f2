SELECT r.number, r.base_number, r.content
FROM revision AS r
INNER JOIN publication AS p ON p.revision_number = r.number
WHERE r.number = @number;
