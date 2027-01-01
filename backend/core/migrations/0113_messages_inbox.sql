-- Piece 3F: every message for a client, as the client read it. The app shows
-- it again at any time, also when no SMS went out. Codes are never here.
CREATE TABLE messages.inbox (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id  uuid NOT NULL,
    kind       text NOT NULL,
    -- Title and text, closed.
    sealed     bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    read_at    timestamptz
) PARTITION BY RANGE (id);
CREATE INDEX inbox_client ON messages.inbox (client_id, id DESC);
CREATE INDEX inbox_unread ON messages.inbox (client_id) WHERE read_at IS NULL;
INSERT INTO platform.split_table VALUES ('messages.inbox', 'month', 800, 90);
GRANT SELECT ON messages.inbox TO binas_app;
GRANT INSERT (id, client_id, kind, sealed), UPDATE (read_at) ON messages.inbox TO binas_app;
SELECT platform.add_parts(120);

-- How a client wants to hear of things besides the inbox. Messages about
-- safety go out whatever is here. Without a row everything goes out.
CREATE TABLE messages.choice (
    client_id uuid PRIMARY KEY,
    sms       boolean NOT NULL,
    email     boolean NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (sms, email, change_id) ON messages.choice TO binas_app;
