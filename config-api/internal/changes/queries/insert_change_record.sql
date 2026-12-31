INSERT INTO change_record (
    revision_number, actor_issuer, actor_subject, actor_name, domain, action, old_values, new_values
) VALUES (
    @revision_number, @actor_issuer, @actor_subject, @actor_name, @domain, @action, @old_values, @new_values
)
RETURNING changed_at;
