-- Messages to partners. The core decides that something is sent and keeps the
-- books; this program sends it and remembers what came back.

CREATE SCHEMA traffic;
GRANT USAGE ON SCHEMA traffic TO binas_app;

-- One row for each message, with the number that the core gave it. It is written
-- before the message goes out. After a crash the row says "sending", so the same
-- message never goes out again.
CREATE TABLE traffic.message (
    id          uuid PRIMARY KEY,
    partner_id  uuid NOT NULL,
    service     text NOT NULL CHECK (length(service) BETWEEN 1 AND 30),
    moves_money boolean NOT NULL,
    test        boolean NOT NULL,
    reference   text NOT NULL CHECK (length(reference) <= 60),
    amount      text NOT NULL CHECK (length(amount) <= 40),
    began_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- empty while it is on its way
    result      text CHECK (result IN ('paid', 'failed', 'unknown', 'not_sent')),
    code        text NOT NULL DEFAULT '',
    problem     text NOT NULL DEFAULT '',
    took_ms     integer CHECK (took_ms >= 0),
    -- what we sent and what we read, with hidden names and numbers
    sent        text NOT NULL,
    answered    text NOT NULL DEFAULT ''
) PARTITION BY RANGE (id);
CREATE INDEX message_partner ON traffic.message (partner_id, id DESC);
CREATE INDEX message_reference ON traffic.message (reference);
INSERT INTO platform.split_table VALUES ('traffic.message', 'week', 400, 30);
GRANT SELECT, INSERT, UPDATE (result, code, problem, took_ms, answered) ON traffic.message TO binas_app;

SELECT platform.add_parts(120);
