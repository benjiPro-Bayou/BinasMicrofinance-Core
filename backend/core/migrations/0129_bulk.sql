-- Piece 3K: one message to many clients, and messages that go out by
-- themselves. Both are handed over in the order of the keys of who gets them,
-- and the place where we are is saved with the messages. So a pause or a
-- failure can never give anybody the same one twice.

CREATE SCHEMA bulk;
GRANT USAGE ON SCHEMA bulk TO binas_app;

CREATE TABLE bulk.rule (
    only_row   boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    sms_price  platform.amount NOT NULL CHECK (sms_price >= 0),
    currency   text NOT NULL,
    per_minute integer NOT NULL CHECK (per_minute BETWEEN 60 AND 60000),
    change_id  uuid NOT NULL REFERENCES platform.change,
    version    integer NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON bulk.rule TO binas_app;

-- When the last ones were handed over. Its lock lets one server do it.
CREATE TABLE bulk.pace (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    at       timestamptz NOT NULL
);
INSERT INTO bulk.pace (at) VALUES (now());
GRANT SELECT, UPDATE ON bulk.pace TO binas_app;

CREATE TABLE bulk.automatic (
    id          uuid PRIMARY KEY,
    content     jsonb NOT NULL,
    active      boolean NOT NULL,
    stopped_why text CHECK (stopped_why IS NULL OR NOT active),
    through     date,             -- events until this day were looked at
    change_id   uuid NOT NULL REFERENCES platform.change,
    version     integer NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON bulk.automatic TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON bulk.automatic FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE bulk.message (
    id           uuid PRIMARY KEY,
    -- One that went out by itself: for which event or date. Never twice.
    automatic_id uuid REFERENCES bulk.automatic,
    event_on     date,
    content      jsonb NOT NULL,
    state        text NOT NULL CHECK (state IN ('waiting', 'sending', 'paused', 'stopped', 'done')),
    reason       text,
    people       integer NOT NULL,
    sms          integer NOT NULL,
    cost         platform.amount NOT NULL,
    currency     text NOT NULL,
    start_at     timestamptz NOT NULL,
    after        uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    reached      integer NOT NULL DEFAULT 0,
    handed_at    timestamptz,
    ended_at     timestamptz,
    results      jsonb NOT NULL DEFAULT '[]',
    counted_at   timestamptz,
    change_id    uuid NOT NULL REFERENCES platform.change,
    version      integer NOT NULL,
    CHECK ((automatic_id IS NULL) = (event_on IS NULL)),
    CHECK ((state IN ('stopped', 'done')) = (ended_at IS NOT NULL))
);
CREATE UNIQUE INDEX message_once ON bulk.message (automatic_id, event_on);
CREATE INDEX message_by_hand ON bulk.message (id) WHERE automatic_id IS NULL;
CREATE INDEX message_open ON bulk.message (handed_at, id) WHERE state IN ('waiting', 'sending');
CREATE INDEX message_held ON bulk.message (id) WHERE state IN ('paused', 'stopped');
CREATE INDEX message_ended ON bulk.message (ended_at) WHERE ended_at IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (state, reason, after, reached, handed_at, ended_at, results, counted_at, change_id, version) ON bulk.message TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON bulk.message FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
