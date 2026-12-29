INSERT INTO revision (number, base_number, content)
SELECT
    greatest((extract(EPOCH FROM clock_timestamp()) * 1000000)::bigint, coalesce(max(r.number), 0) + 1),
    @base_number::bigint,
    @content::jsonb
FROM revision AS r
RETURNING number;
