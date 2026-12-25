-- Piece 2G: the meetings of the credit committee. What its members said about
-- a loan stands at the request (approvals.step).

CREATE SCHEMA committee;
GRANT USAGE ON SCHEMA committee TO binas_app;

CREATE TABLE committee.meeting (
    id        uuid PRIMARY KEY,
    office_id uuid NOT NULL,          -- whose applications it looks at, with the offices below
    held_on   date NOT NULL,
    starts_at text NOT NULL CHECK (starts_at ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    place     text NOT NULL CHECK (length(place) BETWEEN 1 AND 100),
    members   uuid[] NOT NULL CHECK (cardinality(members) BETWEEN 2 AND 20), -- users
    note      text CHECK (length(note) BETWEEN 1 AND 2000),
    state     text NOT NULL CHECK (state IN ('planned', 'held', 'cancelled')),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX meeting_office ON committee.meeting (office_id, held_on DESC, id DESC);
CREATE INDEX meeting_day ON committee.meeting (held_on DESC, id DESC);

GRANT SELECT, INSERT, UPDATE (held_on, starts_at, place, members, note, state, version, change_id) ON committee.meeting TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON committee.meeting FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
