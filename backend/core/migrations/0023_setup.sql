-- Piece 1Q: the setup wizard. What a step still misses is read from the
-- records themselves each time, so it is not here. Here is only what two
-- people looked at and found right, because the values that a new institution
-- starts with are samples until somebody says so.

CREATE SCHEMA setup;
GRANT USAGE ON SCHEMA setup TO binas_app;

CREATE TABLE setup.step (
    name       text PRIMARY KEY CHECK (name ~ '^[a-z][a-z_]{1,40}$'),
    confirmed  boolean NOT NULL,
    -- What there was when they looked, in words.
    found      text NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    changed_by uuid NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change,
    version    integer NOT NULL CHECK (version > 0)
);
GRANT SELECT, INSERT, UPDATE ON setup.step TO binas_app;
