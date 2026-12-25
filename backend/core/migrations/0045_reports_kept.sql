-- Piece 2J: reports that are sent by time or made in the background, and kept.

ALTER TABLE reports.version ADD hidden text[] NOT NULL DEFAULT '{}'; -- the columns that show only their last digits
ALTER TABLE reports.run DROP CONSTRAINT run_what_check;
ALTER TABLE reports.run ADD CONSTRAINT run_what_check CHECK (what IN ('tried', 'seen', 'printed', 'excel', 'csv', 'made'));

CREATE TABLE reports.schedule (
    id        uuid CONSTRAINT schedule_pkey PRIMARY KEY,
    version   integer NOT NULL CHECK (version > 0),
    report_id uuid NOT NULL REFERENCES reports.report,
    -- Only people of this office and below it get the report. Empty for all.
    office_id uuid,
    choices   jsonb NOT NULL, -- without days, which follow from the time
    every     text NOT NULL CHECK (every IN ('day', 'week', 'month')),
    weekday   smallint CHECK (weekday BETWEEN 1 AND 7),
    month_day smallint CHECK (month_day BETWEEN 1 AND 31),
    at        text NOT NULL CHECK (at ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    form      text NOT NULL CHECK (form IN ('screen', 'excel', 'csv')),
    large     boolean NOT NULL,
    people    uuid[] NOT NULL,
    roles     uuid[] NOT NULL,
    status    text NOT NULL CHECK (status IN ('active', 'off')),
    next_at   timestamptz,
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((every = 'week') = (weekday IS NOT NULL) AND (every = 'month') = (month_day IS NOT NULL)),
    CHECK (cardinality(people) + cardinality(roles) > 0),
    CHECK ((status = 'active') = (next_at IS NOT NULL))
);
CREATE INDEX schedule_due ON reports.schedule (next_at) WHERE next_at IS NOT NULL;
GRANT SELECT, INSERT, UPDATE ON reports.schedule TO binas_app;

-- One report for one person. The content lies in the file storage.
CREATE TABLE reports.kept (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    schedule_id uuid REFERENCES reports.schedule, -- empty when the person asked for it
    due_at      timestamptz NOT NULL,
    report_id   uuid NOT NULL REFERENCES reports.report,
    user_id     uuid NOT NULL,
    choices     jsonb NOT NULL,
    form        text NOT NULL CHECK (form IN ('screen', 'excel', 'csv')),
    large       boolean NOT NULL,
    change_id   uuid REFERENCES platform.change, -- the approval of a large file
    state       text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'running', 'ready', 'failed', 'stopped', 'removed')),
    tries       smallint NOT NULL DEFAULT 0,
    -- The next try. While it runs: when another server takes it over.
    next_at     timestamptz,
    run_id      uuid REFERENCES reports.run,
    file_id     uuid,
    digits      boolean NOT NULL DEFAULT false, -- shows whole numbers that others see hidden
    ready_at    timestamptz,
    problem     text,
    UNIQUE (schedule_id, due_at, user_id),
    CHECK ((state IN ('waiting', 'running')) = (next_at IS NOT NULL)),
    CHECK (state <> 'ready' OR num_nonnulls(run_id, file_id, ready_at) = 3),
    CHECK (NOT large OR num_nonnulls(change_id, schedule_id) > 0)
);
CREATE INDEX kept_of_user ON reports.kept (user_id, id);
CREATE INDEX kept_of_schedule ON reports.kept (schedule_id, id) WHERE schedule_id IS NOT NULL;
CREATE INDEX kept_open ON reports.kept (next_at) WHERE next_at IS NOT NULL;
CREATE INDEX kept_old ON reports.kept (ready_at) WHERE state = 'ready';
GRANT SELECT, INSERT, UPDATE (state, tries, next_at, choices, form, run_id, file_id, digits, ready_at, problem) ON reports.kept TO binas_app;
