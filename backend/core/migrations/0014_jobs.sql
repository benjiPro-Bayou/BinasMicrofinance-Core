-- Piece 1L: jobs. A job runs its steps in a fixed order. A step has parts that
-- can run at the same time, and a part remembers the last record that it
-- finished, in the same transaction as the work. So a job that stops in the
-- middle goes on there, and nothing is done twice.

CREATE SCHEMA jobs;
GRANT USAGE ON SCHEMA jobs TO binas_app;

CREATE TABLE jobs.job (
    name    text PRIMARY KEY CHECK (name ~ '^[a-z][a-z_]{1,40}$'),
    runs_at time NOT NULL CHECK (extract(second FROM runs_at) = 0),
    active  boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0)
);
INSERT INTO jobs.job (name, runs_at) VALUES ('day_end', '00:30'), ('clean_up', '04:00');
GRANT SELECT, UPDATE (runs_at, active, version) ON jobs.job TO binas_app;

CREATE TABLE jobs.run (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    job           text NOT NULL REFERENCES jobs.job,
    business_date date NOT NULL,
    by_hand       boolean NOT NULL,
    state         text NOT NULL DEFAULT 'running' CHECK (state IN ('running', 'failed', 'done')),
    started_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at      timestamptz,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((state = 'done') = (ended_at IS NOT NULL))
);
-- One day ends once, and a job does not run beside itself.
CREATE UNIQUE INDEX run_day ON jobs.run (business_date) WHERE job = 'day_end';
CREATE UNIQUE INDEX run_open ON jobs.run (job) WHERE state <> 'done';
CREATE INDEX run_job ON jobs.run (job, id);
GRANT SELECT, INSERT (job, business_date, by_hand, change_id), UPDATE (state, ended_at) ON jobs.run TO binas_app;

-- A step is here once its parts were made.
CREATE TABLE jobs.step (
    run_id     uuid NOT NULL REFERENCES jobs.run,
    name       text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at   timestamptz,
    PRIMARY KEY (run_id, name)
);
GRANT SELECT, INSERT (run_id, name), UPDATE (ended_at) ON jobs.step TO binas_app;

CREATE TABLE jobs.part (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    run_id     uuid NOT NULL,
    step       text NOT NULL,
    name       text NOT NULL,
    about      uuid, -- for example the district
    state      text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'failed', 'done')),
    last_id    uuid, -- the last record that is finished
    records    bigint NOT NULL DEFAULT 0,
    tries      integer NOT NULL DEFAULT 0,
    repeated   integer NOT NULL DEFAULT 0,
    error      text,
    started_at timestamptz,
    ended_at   timestamptz,
    UNIQUE (run_id, step, name),
    FOREIGN KEY (run_id, step) REFERENCES jobs.step
);
GRANT SELECT, INSERT (run_id, step, name, about), UPDATE (state, last_id, records, tries, repeated, error, started_at, ended_at) ON jobs.part TO binas_app;

-- What finished stays finished.
CREATE FUNCTION jobs.stays_done() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'this work is finished and is not done again' USING ERRCODE = 'check_violation', CONSTRAINT = 'stays_done';
END $$;
CREATE TRIGGER stays_done BEFORE UPDATE ON jobs.part FOR EACH ROW WHEN (OLD.state = 'done') EXECUTE FUNCTION jobs.stays_done();
CREATE TRIGGER stays_done BEFORE UPDATE ON jobs.run FOR EACH ROW WHEN (OLD.state = 'done') EXECUTE FUNCTION jobs.stays_done();

-- One record that could not be done. The others went on.
CREATE TABLE jobs.trouble (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    part_id   uuid NOT NULL REFERENCES jobs.part,
    record_id uuid NOT NULL,
    error     text NOT NULL,
    UNIQUE (part_id, record_id)
);
GRANT SELECT, INSERT (part_id, record_id, error) ON jobs.trouble TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON jobs.trouble FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
