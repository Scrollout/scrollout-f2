-- Only one change at a time. The lock ends with the transaction.
SELECT pg_advisory_xact_lock(1);
