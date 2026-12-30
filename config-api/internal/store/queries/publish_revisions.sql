-- Each revision, also one that a newer one has already replaced: smtp-access must know all bases.
INSERT INTO publication (revision_number)
SELECT r.number
FROM revision AS r
WHERE NOT EXISTS (SELECT FROM publication AS p WHERE p.revision_number = r.number)
ORDER BY r.number
ON CONFLICT DO NOTHING;
