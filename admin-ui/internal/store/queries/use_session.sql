UPDATE session SET last_used_at = clock_timestamp() WHERE id_hash = @id_hash;
