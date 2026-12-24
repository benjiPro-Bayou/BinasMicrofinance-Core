-- Piece 1F: notifications for one user, shown in the portal.
CREATE TABLE messages.notice (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid NOT NULL,
    kind       text NOT NULL,
    title      text NOT NULL CHECK (title <> ''),
    text       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    read_at    timestamptz
) PARTITION BY RANGE (id);
CREATE INDEX notice_user ON messages.notice (user_id, id DESC);
CREATE INDEX notice_unread ON messages.notice (user_id) WHERE read_at IS NULL;
INSERT INTO platform.split_table VALUES ('messages.notice', 'month', 400, 90);
GRANT SELECT ON messages.notice TO binas_app;
GRANT INSERT (user_id, kind, title, text), UPDATE (read_at) ON messages.notice TO binas_app;
SELECT platform.add_parts(120);
