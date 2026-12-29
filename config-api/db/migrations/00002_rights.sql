-- +goose Up

-- Each role gets only the columns that it needs. The times are missing in each INSERT right: the database clock sets them.
GRANT SELECT ON revision, change_record, publication, refusal, apply_result, current_publication TO "config-read";

GRANT SELECT ON revision TO "config-write";
GRANT INSERT (number, base_number, content) ON revision TO "config-write";
GRANT SELECT (revision_number, domain, changed_at) ON change_record TO "config-write";
GRANT INSERT (
    revision_number, actor_issuer, actor_subject, actor_name, domain, action, old_values, new_values
) ON change_record TO "config-write";
GRANT SELECT (revision_number, result) ON apply_result TO "config-write";

GRANT SELECT (number, base_number) ON revision TO "config-worker";
GRANT SELECT ON publication, refusal, apply_result, current_publication TO "config-worker";
GRANT INSERT (revision_number) ON publication TO "config-worker";
GRANT INSERT (revision_number, reason) ON refusal TO "config-worker";
GRANT INSERT (revision_number, result) ON apply_result TO "config-worker";
GRANT UPDATE (number) ON current_publication TO "config-worker";

-- A table without a matching rule shows no row and takes no row.
ALTER TABLE revision ENABLE ROW LEVEL SECURITY;
ALTER TABLE change_record ENABLE ROW LEVEL SECURITY;
ALTER TABLE publication ENABLE ROW LEVEL SECURITY;
ALTER TABLE refusal ENABLE ROW LEVEL SECURITY;
ALTER TABLE apply_result ENABLE ROW LEVEL SECURITY;
ALTER TABLE current_publication ENABLE ROW LEVEL SECURITY;

-- F2 has no tenants: each role with a read right sees all rows.
CREATE POLICY read_all ON revision FOR SELECT TO "config-read", "config-write", "config-worker" USING (true);
CREATE POLICY read_all ON change_record FOR SELECT TO "config-read", "config-write" USING (true);
CREATE POLICY read_all ON publication FOR SELECT TO "config-read", "config-worker" USING (true);
CREATE POLICY read_all ON refusal FOR SELECT TO "config-read", "config-worker" USING (true);
CREATE POLICY read_all ON apply_result FOR SELECT TO "config-read", "config-write", "config-worker" USING (true);
CREATE POLICY read_all ON current_publication FOR SELECT TO "config-read", "config-worker" USING (true);

-- A rule on a table cannot read the same table, so this function reads it with the rights of the owner.
-- +goose StatementBegin
CREATE FUNCTION newest_revision() RETURNS bigint
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public
AS $$ SELECT coalesce(max(number), 0) FROM public.revision $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION newest_revision() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION newest_revision() TO "config-write";

CREATE POLICY only_a_higher_number ON revision FOR INSERT TO "config-write"
WITH CHECK (number > newest_revision());

CREATE POLICY only_for_the_newest_revision ON change_record FOR INSERT TO "config-write"
WITH CHECK (revision_number = newest_revision());

CREATE POLICY never_a_failed_revision ON publication FOR INSERT TO "config-worker"
WITH CHECK (NOT EXISTS (
    SELECT FROM apply_result AS a WHERE a.revision_number = publication.revision_number AND a.result = 'failed'
));

CREATE POLICY only_published_without_a_result ON refusal FOR INSERT TO "config-worker"
WITH CHECK (
    EXISTS (SELECT FROM publication AS p WHERE p.revision_number = refusal.revision_number)
    AND NOT EXISTS (SELECT FROM apply_result AS a WHERE a.revision_number = refusal.revision_number)
);

-- `failed` needs a refusal, and `applied` must not have one.
CREATE POLICY only_published_and_as_refused ON apply_result FOR INSERT TO "config-worker"
WITH CHECK (
    EXISTS (SELECT FROM publication AS p WHERE p.revision_number = apply_result.revision_number)
    AND (result = 'failed') = EXISTS (SELECT FROM refusal AS r WHERE r.revision_number = apply_result.revision_number)
);

CREATE POLICY only_a_published_number ON current_publication FOR UPDATE TO "config-worker"
USING (true)
WITH CHECK (EXISTS (SELECT FROM publication AS p WHERE p.revision_number = current_publication.number));
