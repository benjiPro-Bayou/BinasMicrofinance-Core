-- Piece 1G: roles, the role matrix, the review of access and emergency access.

CREATE TABLE access.role (
    id            uuid PRIMARY KEY,
    name          text NOT NULL CHECK (name <> ''),
    description   text NOT NULL,
    -- Where it applies, counted from the office of the assignment.
    offices       text NOT NULL CHECK (offices IN ('own', 'below', 'all')),
    working_hours boolean NOT NULL, -- only on working days, in the working hours
    known_network boolean NOT NULL, -- only from a network of the institution
    needs_app     boolean NOT NULL,
    exports       boolean NOT NULL, -- may take data out of the system
    status        text NOT NULL CHECK (status IN ('active', 'disabled')),
    version       integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX role_name ON access.role (lower(name));
GRANT SELECT, INSERT, UPDATE ON access.role TO binas_app;

-- A cell of the matrix. No row means: not allowed. So nobody may use an
-- action that a new release brings.
CREATE TABLE access.role_right (
    role_id uuid NOT NULL REFERENCES access.role,
    action  text NOT NULL CHECK (action ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    level   text NOT NULL CHECK (level IN ('see', 'make', 'check', 'both')),
    -- In the base currency; only for actions that move money.
    largest platform.amount CHECK (largest > 0),
    PRIMARY KEY (role_id, action)
);
CREATE INDEX role_right_action ON access.role_right (action);
GRANT SELECT, INSERT, UPDATE, DELETE ON access.role_right TO binas_app;

CREATE TABLE access.user_role (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id   uuid NOT NULL REFERENCES access.user_account,
    role_id   uuid NOT NULL REFERENCES access.role,
    office_id uuid, -- nothing: the office of the user, also after a move
    starts_on date NOT NULL,
    ends_on   date CHECK (ends_on >= starts_on),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX user_role_user ON access.user_role (user_id);
CREATE INDEX user_role_role ON access.user_role (role_id);
GRANT SELECT, INSERT, DELETE ON access.user_role TO binas_app;

-- Every state the matrix ever had, whole.
CREATE TABLE access.matrix_version (
    number    integer PRIMARY KEY CHECK (number > 0),
    made_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    made_by   uuid, -- nothing: the server itself
    changes   jsonb NOT NULL, -- what differs from the version before, for people
    content   jsonb NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON access.matrix_version TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON access.matrix_version
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Two rights that one person should not have together.
CREATE TABLE access.conflict (
    id            uuid PRIMARY KEY,
    first_action  text NOT NULL,
    first_level   text NOT NULL CHECK (first_level IN ('see', 'make', 'check')),
    second_action text NOT NULL,
    second_level  text NOT NULL CHECK (second_level IN ('see', 'make', 'check')),
    refuse        boolean NOT NULL, -- otherwise it only warns
    why           text NOT NULL,
    status        text NOT NULL CHECK (status IN ('active', 'disabled')),
    version       integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((first_action, first_level) <> (second_action, second_level))
);
GRANT SELECT, INSERT, UPDATE ON access.conflict TO binas_app;

-- Managers confirm the roles of their people.
CREATE TABLE access.review (
    id            uuid PRIMARY KEY,
    starts_on     date NOT NULL,
    answers_until date NOT NULL,
    closed_at     timestamptz,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK (answers_until >= starts_on)
);
CREATE UNIQUE INDEX review_one_open ON access.review ((true)) WHERE closed_at IS NULL;
GRANT SELECT, INSERT ON access.review TO binas_app;
GRANT UPDATE (closed_at) ON access.review TO binas_app;

CREATE TABLE access.review_answer (
    review_id uuid NOT NULL REFERENCES access.review,
    user_id   uuid NOT NULL REFERENCES access.user_account,
    answer    text NOT NULL CHECK (answer IN ('keep', 'take', 'none')), -- none: nobody answered in time
    taken     jsonb NOT NULL, -- names of the roles that ended
    note      text NOT NULL,
    by_user   uuid, -- nothing: the system, after the last day
    at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (review_id, user_id),
    CHECK (by_user IS DISTINCT FROM user_id)
);
GRANT SELECT, INSERT ON access.review_answer TO binas_app;

-- One right for a few hours, agreed by two people who neither asked for it
-- nor get it.
CREATE TABLE access.emergency (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES access.user_account,
    action     text NOT NULL,
    hours      smallint NOT NULL CHECK (hours BETWEEN 1 AND 12),
    why        text NOT NULL CHECK (why <> ''),
    asked_by   uuid NOT NULL REFERENCES access.user_account,
    asked_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    starts_at  timestamptz,
    ends_at    timestamptz,
    refused_at timestamptz,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((starts_at IS NULL) = (ends_at IS NULL)),
    CHECK (ends_at <= starts_at + make_interval(hours => hours))
);
CREATE INDEX emergency_user ON access.emergency (user_id, ends_at);
GRANT SELECT, INSERT ON access.emergency TO binas_app;
GRANT UPDATE (starts_at, ends_at, refused_at) ON access.emergency TO binas_app;

CREATE TABLE access.emergency_answer (
    emergency_id uuid NOT NULL REFERENCES access.emergency,
    user_id      uuid NOT NULL REFERENCES access.user_account,
    agreed       boolean NOT NULL,
    at           timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (emergency_id, user_id)
);
GRANT SELECT, INSERT ON access.emergency_answer TO binas_app;

CREATE FUNCTION access.emergency_needs_two() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.ends_at IS NOT NULL AND NEW.ends_at > OLD.ends_at THEN
        RAISE EXCEPTION 'emergency access is never made longer' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF OLD.starts_at IS NULL AND NEW.starts_at IS NOT NULL AND (
        SELECT count(*) FROM access.emergency_answer
        WHERE emergency_id = NEW.id AND agreed AND user_id NOT IN (NEW.user_id, NEW.asked_by)) < 2 THEN
        RAISE EXCEPTION 'two other people must agree' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER emergency_needs_two BEFORE UPDATE ON access.emergency
    FOR EACH ROW EXECUTE FUNCTION access.emergency_needs_two();

-- What each user holds. Emergency access counts like a role of its own.
CREATE VIEW access.held AS
    SELECT a.user_id, coalesce(a.office_id, u.office_id) AS office_id, r.id AS role_id, r.offices, r.working_hours, r.known_network,
        r.exports, r.needs_app, x.action, x.level, x.largest, a.starts_on, a.ends_on
    FROM access.user_role a
    JOIN access.user_account u ON u.id = a.user_id
    JOIN access.role r ON r.id = a.role_id AND r.status = 'active'
    JOIN access.role_right x ON x.role_id = r.id
    UNION ALL
    SELECT e.user_id, u.office_id, NULL, 'all', false, false, false, false, e.action, 'make', NULL, '-infinity', NULL
    FROM access.emergency e
    JOIN access.user_account u ON u.id = e.user_id
    WHERE clock_timestamp() >= e.starts_at AND clock_timestamp() < e.ends_at;
GRANT SELECT ON access.held TO binas_app;

-- An administrator can give every other user what they need: roles, and rights
-- to roles, in all offices and at any hour.
CREATE VIEW access.administrator AS
    SELECT user_id, starts_on, ends_on FROM access.held WHERE action = 'access.user.give_roles' AND level IN ('make', 'both') AND offices = 'all' AND NOT working_hours AND role_id IS NOT NULL
    INTERSECT
    SELECT user_id, starts_on, ends_on FROM access.held WHERE action = 'access.matrix.save' AND level IN ('make', 'both') AND offices = 'all' AND NOT working_hours AND role_id IS NOT NULL;
GRANT SELECT ON access.administrator TO binas_app;

-- Before this piece an administrator was a mark on the user.
ALTER TABLE access.user_account DROP COLUMN administrator;
