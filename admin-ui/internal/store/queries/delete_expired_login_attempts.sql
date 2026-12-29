DELETE FROM login_attempt WHERE login_attempt_has_expired(created_at);
