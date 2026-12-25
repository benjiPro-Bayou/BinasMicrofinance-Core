-- Piece 2K, the last part: ratios that the authority limits, and the reports
-- that it wants. The database keeps:
--   * one figure of each ratio for each day, as the books had it that evening;
--   * one row for each report and period, with its last day;
--   * every file that was made, with what the checks said and who said yes.

CREATE SCHEMA authority;
GRANT USAGE ON SCHEMA authority TO binas_app;

CREATE TABLE authority.ratio (
    id        uuid PRIMARY KEY,
    name      text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    active    boolean NOT NULL,
    at_least  boolean NOT NULL,
    limit_at  numeric NOT NULL CHECK (limit_at BETWEEN 0 AND 10000),
    warn_at   numeric NOT NULL CHECK (warn_at BETWEEN 0 AND 10000),
    top       jsonb NOT NULL,
    bottom    jsonb NOT NULL,
    basis     text NOT NULL CHECK (length(basis) BETWEEN 1 AND 300),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK (CASE WHEN at_least THEN warn_at >= limit_at ELSE warn_at <= limit_at END)
);
CREATE UNIQUE INDEX ratio_name ON authority.ratio (lower(name));
GRANT SELECT, INSERT, UPDATE (name, active, at_least, limit_at, warn_at, top, bottom, basis, version, change_id) ON authority.ratio TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON authority.ratio FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE authority.ratio_day (
    ratio_id uuid NOT NULL REFERENCES authority.ratio,
    on_day   date NOT NULL,
    top      numeric NOT NULL,
    bottom   numeric NOT NULL,
    percent  numeric,           -- nothing when the lower part is not above zero
    limit_at numeric NOT NULL,  -- as it was that day
    warn_at  numeric NOT NULL,
    state    text NOT NULL CHECK (state IN ('fine', 'warning', 'broken', 'unknown')),
    told     boolean NOT NULL,
    PRIMARY KEY (ratio_id, on_day),
    CHECK ((percent IS NULL) = (state = 'unknown'))
);
CREATE INDEX ratio_day_tell ON authority.ratio_day (on_day) WHERE NOT told;
GRANT SELECT, INSERT, UPDATE (told) ON authority.ratio_day TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON authority.ratio_day FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE authority.form (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    goes_to     text NOT NULL CHECK (length(goes_to) BETWEEN 1 AND 100),
    active      boolean NOT NULL,
    every       text NOT NULL CHECK (every IN ('week', 'month', 'quarter', 'year')),
    days        integer NOT NULL CHECK (days BETWEEN 0 AND 366),
    remind_days integer NOT NULL CHECK (remind_days BETWEEN 0 AND 60),
    first_on    date NOT NULL,
    report_id   uuid,
    file        text NOT NULL CHECK (file IN ('excel', 'csv')),
    lines       jsonb NOT NULL,
    closed      boolean NOT NULL,
    equal       jsonb NOT NULL,
    questions   text[] NOT NULL,
    basis       text NOT NULL CHECK (length(basis) BETWEEN 1 AND 300),
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CHECK ((report_id IS NOT NULL) = (jsonb_array_length(lines) = 0))
);
CREATE UNIQUE INDEX form_name ON authority.form (lower(name));
GRANT SELECT, INSERT, UPDATE (name, goes_to, active, every, days, remind_days, first_on, report_id, file, lines, closed, equal, questions, basis, version, change_id) ON authority.form TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON authority.form FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- One report of one period.
CREATE TABLE authority.report (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    form_id    uuid NOT NULL REFERENCES authority.form,
    from_day   date NOT NULL,
    until_day  date NOT NULL,
    due_on     date NOT NULL,
    state      text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'ready', 'sent')),
    told_on    date,              -- the last day on which people heard about it
    version    integer NOT NULL DEFAULT 1,
    change_id  uuid REFERENCES platform.change,
    CHECK (from_day <= until_day AND until_day <= due_on),
    CONSTRAINT report_once UNIQUE (form_id, until_day)
);
CREATE INDEX report_due ON authority.report (due_on, id) WHERE state <> 'sent';
GRANT SELECT, INSERT, UPDATE (due_on, state, told_on, version, change_id) ON authority.report TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON authority.report FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE authority.version (
    report_id   uuid NOT NULL REFERENCES authority.report,
    number      integer NOT NULL CHECK (number > 0),
    state       text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'approved', 'sent', 'replaced')),
    reason      text CHECK (length(reason) BETWEEN 1 AND 300),
    made_by     uuid NOT NULL,
    made_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    checks      jsonb NOT NULL,
    name        text NOT NULL,
    sealed      bytea NOT NULL,
    change_id   uuid NOT NULL REFERENCES platform.change, -- who made it
    approval_id uuid REFERENCES platform.change,          -- who asked and who said yes
    sent_on     date,
    receipt     text CHECK (length(receipt) BETWEEN 1 AND 60),
    sent_by     uuid REFERENCES platform.change,
    PRIMARY KEY (report_id, number),
    CHECK (state NOT IN ('approved', 'sent') OR approval_id IS NOT NULL),
    CHECK (num_nonnulls(sent_on, receipt, sent_by) = CASE state WHEN 'sent' THEN 3 ELSE 0 END)
);
CREATE UNIQUE INDEX version_ready ON authority.version (report_id) WHERE state = 'approved';
GRANT SELECT, INSERT, UPDATE (state, approval_id, sent_on, receipt, sent_by) ON authority.version TO binas_app;
CREATE TRIGGER sent_stays BEFORE UPDATE ON authority.version FOR EACH ROW WHEN (OLD.state IN ('sent', 'replaced')) EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON authority.version FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
