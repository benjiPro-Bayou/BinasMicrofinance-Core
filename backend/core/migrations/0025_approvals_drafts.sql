-- A form that somebody began and did not send yet. It is only for that person,
-- it changes nothing, and it is removed some time after it was saved last.

CREATE TABLE approvals.draft (
    id       uuid PRIMARY KEY,
    user_id  uuid NOT NULL,
    kind     text NOT NULL CHECK (kind ~ '^[a-z_]{1,40}$'),
    title    text NOT NULL,
    content  bytea NOT NULL, -- sealed
    version  integer NOT NULL,
    saved_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX draft_user ON approvals.draft (user_id, saved_at);
CREATE INDEX draft_old ON approvals.draft (saved_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON approvals.draft TO binas_app;
