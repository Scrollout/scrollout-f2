-- The owner of the tables makes all rows older. No service can do this.
UPDATE session SET created_at = created_at - @total::interval, last_used_at = last_used_at - @idle::interval;
