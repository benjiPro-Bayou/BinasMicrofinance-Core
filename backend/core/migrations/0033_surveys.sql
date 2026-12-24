-- Piece 2B: what clients answered in a survey. The questions stand in the
-- version of the survey, which never changes, so a line has only the places
-- of the answers. With millions of clients that keeps it small.

CREATE SCHEMA surveys;
GRANT USAGE ON SCHEMA surveys TO binas_app;

CREATE TABLE surveys.taken (
    id             uuid PRIMARY KEY,
    client_id      uuid NOT NULL,
    survey_id      uuid NOT NULL,
    survey_version integer NOT NULL,
    taken_on       date NOT NULL,
    user_id        uuid NOT NULL,
    answers        smallint[] NOT NULL,   -- for each question the place of the answer, from 0 on
    score          integer NOT NULL,
    reading        text,                  -- what the score meant on that day
    crossed_out    text,                  -- why it does not count
    version        integer NOT NULL,
    change_id      uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX taken_client ON surveys.taken (client_id, id);

GRANT SELECT, INSERT, UPDATE (client_id, crossed_out, version, change_id) ON surveys.taken TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON surveys.taken FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
