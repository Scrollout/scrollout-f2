-- +goose Up

-- One complete set of settings. A row never changes.
CREATE TABLE revision (
    -- Microseconds of the database clock, or the last number plus 1.
    number bigint PRIMARY KEY CHECK (number > 0),
    -- The revision from which this one was built. Null for the first one.
    base_number bigint REFERENCES revision (number) CHECK (base_number < number),
    -- All hosted domains, in the form of PublishedDomain in contracts/published-revisions.tsp.
    content jsonb NOT NULL CHECK (jsonb_typeof(content) = 'array')
);

-- Who changed what, and when.
CREATE TABLE change_record (
    revision_number bigint PRIMARY KEY REFERENCES revision (number),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- `iss` and `sub` of the token identify the person. The name is only for display.
    actor_issuer text NOT NULL,
    actor_subject text NOT NULL,
    actor_name text NOT NULL,
    domain text NOT NULL,
    action text NOT NULL CHECK (action IN ('add', 'change')),
    old_values jsonb CHECK ((old_values IS NULL) = (action = 'add')),
    new_values jsonb NOT NULL
);

-- The table is new, so nobody waits for its lock. CONCURRENTLY does not work in the transaction of a migration.
CREATE INDEX change_record_domain ON change_record (domain, revision_number DESC); -- noqa: PG01

-- A revision that all mail servers may fetch.
CREATE TABLE publication (
    revision_number bigint PRIMARY KEY REFERENCES revision (number),
    published_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- A revision that a mail server refused. The change still waits, until apply_result has its row.
CREATE TABLE refusal (
    revision_number bigint PRIMARY KEY REFERENCES revision (number),
    reason text NOT NULL,
    refused_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- The end of a job. A revision without a row here waits.
CREATE TABLE apply_result (
    revision_number bigint PRIMARY KEY REFERENCES revision (number),
    result text NOT NULL CHECK (result IN ('applied', 'failed')),
    finished_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- Exactly one row. The number is empty before the first publication, and then only grows.
CREATE TABLE current_publication (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    number bigint REFERENCES publication (revision_number)
);

INSERT INTO current_publication (number) VALUES (NULL);
