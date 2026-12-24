-- Messages on their way out. The core decides that a message is sent and keeps
-- the record of it; this program delivers it and remembers how that went.

CREATE SCHEMA delivery;
GRANT USAGE ON SCHEMA delivery TO binas_app;

-- The newest settings of the core, so sending goes on while the core is away.
-- They hold no password and no key.
CREATE TABLE delivery.settings (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    content  jsonb NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    read_at  timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT, UPDATE ON delivery.settings TO binas_app;

-- How far the messages of the core were taken over.
CREATE TABLE delivery.place (
    only_row           boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    transaction_number numeric(20) NOT NULL,
    position           bigint NOT NULL
);
INSERT INTO delivery.place (transaction_number, position) VALUES (0, 0);
GRANT SELECT, UPDATE ON delivery.place TO binas_app;

-- One row for each message, with the number that the core gave it. A message
-- that is read twice is therefore taken once.
CREATE TABLE delivery.message (
    id           uuid PRIMARY KEY,
    kind         text NOT NULL,
    class        text NOT NULL CHECK (class IN ('code', 'security', 'payment', 'reminder', 'bulk')),
    language     text NOT NULL,
    -- Phone, address and the values of the text, closed with our own key. For
    -- a code only the phone is in it, never the code.
    sealed       bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- When to look whether the second way is needed. Empty: there is no second
    -- way, or this was decided.
    second_at    timestamptz,
    second_state text NOT NULL CHECK (second_state IN ('none', 'open', 'used', 'not_needed'))
) PARTITION BY RANGE (id);
CREATE INDEX message_second ON delivery.message (second_at) WHERE second_state = 'open';
INSERT INTO platform.split_table VALUES ('delivery.message', 'week', 400, 30);
GRANT SELECT, INSERT, UPDATE (second_at, second_state) ON delivery.message TO binas_app;

-- One row for each way a message takes.
CREATE TABLE delivery.sending (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    message_id   uuid NOT NULL,
    kind         text NOT NULL,
    -- Three lines: 1 codes and security, 2 payments and reminders, 3 bulk. Each
    -- has its own workers, so a full line never holds up the one before it.
    line         smallint NOT NULL CHECK (line BETWEEN 1 AND 3),
    connection   text NOT NULL,
    second       boolean NOT NULL,
    shown_to     text NOT NULL, -- with hidden digits
    -- sent: the company took it. delivered: the company says it arrived.
    state        text NOT NULL CHECK (state IN ('waiting', 'sent', 'delivered', 'failed')),
    -- When to try again, or, once sent, when to ask whether it arrived.
    next_at      timestamptz,
    tries        smallint NOT NULL DEFAULT 0,
    reference    text,
    text_version integer,
    problem      text NOT NULL DEFAULT '',
    -- Only the test sender fills this, and never for a code.
    test_text    text,
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    sent_at      timestamptz,
    delivered_at timestamptz,
    CONSTRAINT delivered_has_time CHECK ((state = 'delivered') = (delivered_at IS NOT NULL)),
    CONSTRAINT waiting_has_time CHECK (state <> 'waiting' OR next_at IS NOT NULL)
) PARTITION BY RANGE (id);
CREATE INDEX sending_waiting ON delivery.sending (line, next_at) WHERE state = 'waiting';
CREATE INDEX sending_asks ON delivery.sending (next_at) WHERE state = 'sent' AND next_at IS NOT NULL;
CREATE INDEX sending_failed ON delivery.sending (id) WHERE state = 'failed';
CREATE INDEX sending_message ON delivery.sending (message_id);
INSERT INTO platform.split_table VALUES ('delivery.sending', 'week', 400, 30);
GRANT SELECT, INSERT, UPDATE (state, next_at, tries, reference, text_version, problem, test_text, sent_at, delivered_at)
    ON delivery.sending TO binas_app;

SELECT platform.add_parts(120);
