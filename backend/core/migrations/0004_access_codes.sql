-- One-time codes. Only a keyed hash is saved, so nobody can read a code here.
CREATE SCHEMA access;
GRANT USAGE ON SCHEMA access TO binas_app;

CREATE TABLE access.code (
    id           uuid PRIMARY KEY,
    -- A code that a second SMS company sends has the number of the first one.
    message_id   uuid NOT NULL,
    subject_kind text NOT NULL CHECK (subject_kind IN ('user', 'client')),
    subject_id   uuid NOT NULL,
    kind         text NOT NULL,
    hash         bytea NOT NULL CHECK (octet_length(hash) = 32),
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    ends_at      timestamptz NOT NULL,
    -- used, replaced by a newer one, stopped after five wrong tries, or not
    -- sent because no company took it
    state        text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'used', 'replaced', 'stopped', 'not_sent')),
    wrong        smallint NOT NULL DEFAULT 0 CHECK (wrong BETWEEN 0 AND 5)
) PARTITION BY RANGE (id);
CREATE INDEX code_subject ON access.code (subject_kind, subject_id, created_at DESC);
CREATE INDEX code_message ON access.code (message_id);
INSERT INTO platform.split_table VALUES ('access.code', 'week', 90, 30);
GRANT SELECT ON access.code TO binas_app;
GRANT INSERT (id, message_id, subject_kind, subject_id, kind, hash, ends_at) ON access.code TO binas_app;
GRANT UPDATE (state, wrong) ON access.code TO binas_app;

-- A code that is over never opens again.
CREATE FUNCTION access.code_ends_once() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.state <> 'open' OR NEW.wrong < OLD.wrong THEN
        RAISE EXCEPTION 'this code is over' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER code_ends_once BEFORE UPDATE ON access.code
    FOR EACH ROW EXECUTE FUNCTION access.code_ends_once();

SELECT platform.add_parts(120);
