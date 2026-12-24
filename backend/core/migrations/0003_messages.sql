-- Piece 1E: which messages exist, how they are sent and to whom. The message
-- program delivers them; it reads what is here and never writes to it.

CREATE SCHEMA messages;
GRANT USAGE ON SCHEMA messages TO binas_app;

-- A kind of message without a row here uses the text and the ways that the
-- program brings along, so a new release never needs to fill this table.
CREATE TABLE messages.rule (
    kind         text PRIMARY KEY CHECK (kind ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    first        text[] NOT NULL CHECK (cardinality(first) > 0 AND first <@ ARRAY['sms', 'email']),
    second       text CHECK (second IN ('sms', 'sms_second', 'email')),
    second_after integer NOT NULL CHECK (second_after BETWEEN 10 AND 86400),
    text_version integer NOT NULL CHECK (text_version > 0),
    version      integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT second_is_another CHECK (second <> ALL (first))
);
GRANT SELECT, INSERT, UPDATE ON messages.rule TO binas_app;

-- Old versions stay, so it can always be shown what a client was told.
CREATE TABLE messages.text (
    kind      text NOT NULL,
    version   integer NOT NULL CHECK (version > 0),
    language  text NOT NULL,
    title     text NOT NULL CHECK (title <> ''),
    body      text NOT NULL CHECK (body <> ''),
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (kind, version, language)
);
GRANT SELECT, INSERT ON messages.text TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE OR TRUNCATE ON messages.text
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE messages.quiet_hours (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    from_time time NOT NULL,
    until     time NOT NULL,
    version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE ON messages.quiet_hours TO binas_app;

-- Passwords and keys are in the Vault. A connection only says where to go.
CREATE TABLE messages.connection (
    name         text PRIMARY KEY CHECK (name IN ('sms', 'sms_second', 'email', 'files')),
    sender       text NOT NULL CHECK (sender IN ('none', 'test', 'gateway', 'smtp', 's3')),
    address      text NOT NULL,
    port         integer NOT NULL CHECK (port BETWEEN 0 AND 65535),
    encryption   text NOT NULL CHECK (encryption IN ('tls', 'starttls', 'none')),
    from_name    text NOT NULL,
    from_address text NOT NULL,
    bucket       text NOT NULL,
    reports      boolean NOT NULL,
    version      integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE ON messages.connection TO binas_app;

-- The test sender shows every sign in code, so a live database refuses it,
-- whatever the program says.
CREATE FUNCTION messages.no_test_in_live() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.sender = 'test' OR (NEW.sender <> 'none' AND NEW.encryption = 'none'))
        AND EXISTS (SELECT FROM platform.installation WHERE environment = 'live') THEN
        RAISE EXCEPTION 'live takes no test sender and no connection without encryption'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'no_test_in_live';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER no_test_in_live BEFORE INSERT OR UPDATE ON messages.connection
    FOR EACH ROW EXECUTE FUNCTION messages.no_test_in_live();

CREATE TABLE messages.hook (
    id        uuid PRIMARY KEY,
    name      text NOT NULL CHECK (name <> ''),
    address   text NOT NULL CHECK (address ~ '^https?://'),
    events    text[] NOT NULL CHECK (cardinality(events) > 0),
    active    boolean NOT NULL,
    version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX hook_name ON messages.hook (lower(name));
GRANT SELECT, INSERT, UPDATE ON messages.hook TO binas_app;

-- Messages for the message program to collect, saved in the transaction of
-- what they tell. The order works like platform.event.
CREATE TABLE messages.outgoing (
    id             uuid PRIMARY KEY DEFAULT uuidv7(),
    transaction_id xid8 NOT NULL DEFAULT pg_current_xact_id(),
    position       bigint GENERATED ALWAYS AS IDENTITY,
    kind           text NOT NULL,
    language       text NOT NULL,
    -- Phone, email address and values, closed.
    sealed         bytea NOT NULL,
    recorded_at    timestamptz NOT NULL DEFAULT clock_timestamp()
) PARTITION BY RANGE (id);
CREATE INDEX outgoing_order ON messages.outgoing (transaction_id, position);
INSERT INTO platform.split_table VALUES ('messages.outgoing', 'week', 90, 30);
GRANT SELECT ON messages.outgoing TO binas_app;
GRANT INSERT (id, kind, language, sealed) ON messages.outgoing TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON messages.outgoing
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

SELECT platform.add_parts(120);
