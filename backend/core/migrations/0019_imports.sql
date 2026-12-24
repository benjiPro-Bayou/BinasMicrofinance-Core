-- Piece 1N: import of old data. A file is read, every row is tried, somebody
-- else approves it, and then the background work adds the good rows. The
-- content of a row can hold personal data, so it is sealed.

CREATE SCHEMA imports;
GRANT USAGE ON SCHEMA imports TO binas_app;

CREATE TABLE imports.file (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    number      bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    kind        text NOT NULL CHECK (kind ~ '^[a-z][a-z_]{1,40}$'),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    hash        bytea NOT NULL CHECK (length(hash) = 32),
    user_id     uuid NOT NULL,
    uploaded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    columns     text[] NOT NULL,
    ignored     text[] NOT NULL, -- columns of the file that no field takes
    rows        integer NOT NULL CHECK (rows > 0),
    -- Several rows can make one record, for example the lines of an entry.
    records     integer NOT NULL CHECK (records BETWEEN 1 AND rows),
    state       text NOT NULL DEFAULT 'trying' CHECK (state IN ('trying', 'tried', 'loading', 'done', 'failed')),
    good        integer NOT NULL DEFAULT 0, -- rows
    wrong       integer NOT NULL DEFAULT 0,
    added       integer NOT NULL DEFAULT 0,
    -- What the old system, the file and this system say about the same thing.
    sums        jsonb NOT NULL,
    tries       integer NOT NULL DEFAULT 0,
    error       text,
    change_id   uuid REFERENCES platform.change,
    ended_at    timestamptz,
    rows_kept   boolean NOT NULL DEFAULT true,
    CHECK ((state IN ('loading', 'done')) <= (change_id IS NOT NULL)),
    CHECK (good + wrong <= rows AND added <= rows)
);
CREATE INDEX file_work ON imports.file (number) WHERE state IN ('trying', 'loading');
-- The same file is not loaded twice.
CREATE UNIQUE INDEX file_once ON imports.file (kind, hash) WHERE state IN ('loading', 'done');
GRANT SELECT, INSERT (id, kind, name, hash, user_id, columns, ignored, rows, records, good, wrong, sums, state),
    UPDATE (state, good, wrong, added, sums, tries, error, change_id, ended_at, rows_kept) ON imports.file TO binas_app;

CREATE FUNCTION imports.stays_done() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NEW.rows_kept AND OLD.rows_kept OR (to_jsonb(NEW) - 'rows_kept') <> (to_jsonb(OLD) - 'rows_kept') THEN
        RAISE EXCEPTION 'this import is finished' USING ERRCODE = 'check_violation', CONSTRAINT = 'import_done';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER stays_done BEFORE UPDATE ON imports.file FOR EACH ROW WHEN (OLD.state = 'done') EXECUTE FUNCTION imports.stays_done();

CREATE TABLE imports.row (
    file_id   uuid NOT NULL REFERENCES imports.file,
    number    integer NOT NULL, -- as Excel shows it
    unit      integer NOT NULL, -- the first row of the same record
    content   bytea NOT NULL,
    state     text NOT NULL CHECK (state IN ('new', 'good', 'wrong', 'added')),
    field     text,
    error     text,
    record_id uuid,
    PRIMARY KEY (file_id, number),
    CHECK ((state = 'wrong') = (error IS NOT NULL)),
    CHECK ((state = 'added') = (record_id IS NOT NULL))
);
CREATE INDEX row_unit ON imports.row (file_id, state, unit, number);
GRANT SELECT, INSERT, UPDATE (state, field, error, record_id), DELETE ON imports.row TO binas_app;

-- What was added stays marked, so that no row is added twice.
CREATE FUNCTION imports.stays_added() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'this row is added and is not added again' USING ERRCODE = 'check_violation', CONSTRAINT = 'row_added';
END $$;
CREATE TRIGGER stays_added BEFORE UPDATE ON imports.row FOR EACH ROW WHEN (OLD.state = 'added') EXECUTE FUNCTION imports.stays_added();
