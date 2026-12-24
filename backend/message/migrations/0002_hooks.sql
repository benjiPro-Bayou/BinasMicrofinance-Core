-- How far each hook has come. Every hook has its own place, so one that does
-- not answer never holds up another, and it goes on where it stopped.
CREATE SCHEMA hooks;
GRANT USAGE ON SCHEMA hooks TO binas_app;

CREATE TABLE hooks.place (
    hook_id            uuid PRIMARY KEY,
    transaction_number numeric(20) NOT NULL,
    position           bigint NOT NULL,
    next_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    tries              integer NOT NULL DEFAULT 0,
    last_good          timestamptz,
    failing_since      timestamptz,
    problem            text NOT NULL DEFAULT ''
);
GRANT SELECT, INSERT, UPDATE ON hooks.place TO binas_app;
