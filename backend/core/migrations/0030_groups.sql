-- Piece 2B: groups and centers. Their record is one of the clients; here is
-- who belongs to them, who leads them, when they meet and who came.

CREATE SCHEMA groups;
GRANT USAGE ON SCHEMA groups TO binas_app;

-- A client in a group, or a group in a center. The last day does not count.
CREATE TABLE groups.member (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    group_id  uuid NOT NULL,
    member_id uuid NOT NULL,
    from_on   date NOT NULL,
    until_on  date,
    reason    text,              -- why it ended
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK (group_id <> member_id),
    CHECK (until_on >= from_on)
);
CREATE UNIQUE INDEX member_one ON groups.member (member_id) WHERE until_on IS NULL;
CREATE INDEX member_group ON groups.member (group_id) WHERE until_on IS NULL;
CREATE INDEX member_before ON groups.member (group_id, until_on) WHERE until_on IS NOT NULL;
CREATE INDEX member_history ON groups.member (member_id, from_on);

-- Who leads a group. The names of the roles come from a code list.
CREATE TABLE groups.role (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    group_id  uuid NOT NULL,
    member_id uuid NOT NULL,
    role      text NOT NULL,
    from_on   date NOT NULL,
    until_on  date,
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK (until_on >= from_on)
);
CREATE UNIQUE INDEX role_one ON groups.role (group_id, member_id, role) WHERE until_on IS NULL;
CREATE INDEX role_member ON groups.role (member_id);

-- When a group or a center meets. A later line counts from its first day on.
CREATE TABLE groups.schedule (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    group_id     uuid NOT NULL,
    starts_on    date NOT NULL,
    before_on    date,           -- from this day on another line counts
    at           text NOT NULL CHECK (at ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    repeats      text NOT NULL CHECK (repeats IN ('day', 'week', 'month')),
    every        smallint NOT NULL CHECK (every BETWEEN 1 AND 12),
    same_weekday boolean NOT NULL DEFAULT false,
    place        text,
    change_id    uuid NOT NULL REFERENCES platform.change,
    CHECK (before_on >= starts_on)
);
CREATE UNIQUE INDEX schedule_now ON groups.schedule (group_id) WHERE before_on IS NULL;
CREATE INDEX schedule_group ON groups.schedule (group_id, starts_on);

-- Who came to a meeting. One line for each meeting, because one for each
-- member would be hundreds of millions in a few years.
CREATE TABLE groups.meeting (
    group_id  uuid NOT NULL,
    held_on   date NOT NULL,
    center_id uuid,              -- the center of the group on that day
    present   uuid[] NOT NULL,
    late      uuid[] NOT NULL,
    absent    uuid[] NOT NULL,
    leave     uuid[] NOT NULL,   -- away with a reason that was told before
    note      text,
    version   integer NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (group_id, held_on)
);
CREATE INDEX meeting_center ON groups.meeting (center_id, held_on) WHERE center_id IS NOT NULL;

GRANT SELECT, INSERT (group_id, member_id, from_on, change_id), UPDATE (member_id, until_on, reason) ON groups.member TO binas_app;
GRANT SELECT, INSERT (group_id, member_id, role, from_on, change_id), UPDATE (member_id, until_on) ON groups.role TO binas_app;
GRANT SELECT, INSERT (group_id, starts_on, at, repeats, every, same_weekday, place, change_id), UPDATE (before_on) ON groups.schedule TO binas_app;
GRANT SELECT, INSERT, UPDATE (center_id, present, late, absent, leave, note, version, change_id) ON groups.meeting TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON groups.member FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON groups.role FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON groups.schedule FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON groups.meeting FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
