SELECT
    c.revision_number, c.changed_at, c.actor_issuer, c.actor_subject, c.actor_name, c.domain, c.action,
    c.old_values, c.new_values, coalesce(a.result, 'waiting')::text AS result, a.finished_at, f.reason
FROM change_record AS c
LEFT JOIN apply_result AS a USING (revision_number)
LEFT JOIN refusal AS f USING (revision_number)
WHERE c.domain = @domain AND c.revision_number < @before
ORDER BY c.revision_number DESC
LIMIT @page_size;
