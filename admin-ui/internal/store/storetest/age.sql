-- The owner of the tables makes all rows older. No service can do this.
UPDATE session SET created_at = created_at - interval 'total_time', last_used_at = last_used_at - interval 'idle_time';
UPDATE login_attempt SET created_at = created_at - interval 'total_time';
