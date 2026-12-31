-- One conditional write: the number never becomes lower.
UPDATE current_publication
SET number = newest.number
FROM (SELECT max(p.revision_number) AS number FROM publication AS p) AS newest
WHERE newest.number > coalesce(current_publication.number, 0);
