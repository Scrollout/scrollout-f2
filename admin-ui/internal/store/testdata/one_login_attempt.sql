-- A wrong number of rows divides by zero.
SELECT 1 / (count(*) = 1)::int FROM login_attempt;
