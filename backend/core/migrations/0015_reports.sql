-- Piece 1M: reports. The core keeps what a report is, who may see it and who
-- opened it. The report program works them out. It has a login of its own, in
-- the group binas_report, that reads the views of the schema "report" and
-- nothing else.

CREATE SCHEMA reports;
GRANT USAGE ON SCHEMA reports TO binas_app;
CREATE SCHEMA report;
GRANT USAGE ON SCHEMA report, platform TO binas_report;
GRANT SELECT ON platform.installation TO binas_report;

CREATE TABLE reports.report (
    id      uuid CONSTRAINT report_pkey PRIMARY KEY,
    name    text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    version integer NOT NULL CHECK (version > 0)
);
CREATE UNIQUE INDEX report_name ON reports.report (lower(name));
GRANT SELECT, INSERT, UPDATE (name, version) ON reports.report TO binas_app;

CREATE TABLE reports.version (
    report_id   uuid NOT NULL REFERENCES reports.report,
    version     integer NOT NULL CHECK (version > 0),
    name        text NOT NULL,
    description text NOT NULL CHECK (length(description) <= 300),
    area        text NOT NULL CHECK (area IN ('accounting', 'offices', 'loans', 'clients', 'savings', 'payments', 'cash', 'compliance')),
    kind        text NOT NULL CHECK (kind IN ('table', 'chart', 'number', 'letter')),
    on_home     boolean NOT NULL,
    dates       text NOT NULL CHECK (dates IN ('none', 'day', 'period')),
    by_currency boolean NOT NULL,
    by_account  boolean NOT NULL,
    by_staff    boolean NOT NULL,
    totals      text[] NOT NULL, -- the columns that have one
    query       text NOT NULL CHECK (length(query) BETWEEN 1 AND 20000),
    letter      text CHECK (length(letter) <= 10000), -- with {Column} for each value
    roles       uuid[] NOT NULL,
    status      text NOT NULL CHECK (status IN ('active', 'off')),
    change_id   uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (report_id, version),
    CHECK ((kind = 'letter') = (letter IS NOT NULL))
);
GRANT SELECT, INSERT ON reports.version TO binas_app;

-- Every report that somebody opened, printed or took out. The key is a secret
-- between the core and the report program: it opens the offices of this run,
-- for a few minutes. So a query cannot choose its offices itself.
CREATE TABLE reports.run (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    number     bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    key        uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    report_id  uuid REFERENCES reports.report, -- empty while somebody tries a new one
    version    integer,
    name       text NOT NULL,
    user_id    uuid NOT NULL,
    what       text NOT NULL CHECK (what IN ('tried', 'seen', 'printed', 'excel', 'csv')),
    user_office_id uuid NOT NULL, -- where the user works
    office_id  uuid, -- the one that was chosen
    offices    uuid[], -- empty for all
    choices    jsonb NOT NULL,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at   timestamptz,
    rows       integer,
    problem    text
);
CREATE INDEX run_by_user ON reports.run (user_id, id);
GRANT SELECT, INSERT (report_id, version, name, user_id, user_office_id, what, office_id, offices, choices), UPDATE (ended_at, rows, problem) ON reports.run TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['version', 'run'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON reports.%I FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON reports.version FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_rewrite BEFORE DELETE ON reports.run FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_second_end BEFORE UPDATE ON reports.run FOR EACH ROW WHEN (OLD.ended_at IS NOT NULL) EXECUTE FUNCTION platform.refuse_rewrite();

-- The offices of the run whose key the report program holds. Without a valid
-- key there are none.
CREATE FUNCTION report.offices() RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT unnest(offices) FROM reports.run
    WHERE key = nullif(current_setting('binas.report_key', true), '')::uuid AND ended_at IS NULL AND started_at > now() - interval '5 minutes'
$$;
CREATE FUNCTION report.everywhere() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT FROM reports.run
    WHERE key = nullif(current_setting('binas.report_key', true), '')::uuid AND ended_at IS NULL AND started_at > now() - interval '5 minutes' AND offices IS NULL)
$$;
REVOKE ALL ON FUNCTION report.offices(), report.everywhere() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION report.offices(), report.everywhere() TO binas_report;
