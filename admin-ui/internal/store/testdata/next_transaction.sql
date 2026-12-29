-- One connection, two transactions. The second one states no hash.
BEGIN;
SELECT set_config('f2.key', repeat('01', 32), true);
SELECT 1 / (count(*) = 3)::int FROM session;
COMMIT;
BEGIN;
SELECT 1 / (count(*) = 2)::int FROM session;
COMMIT;
