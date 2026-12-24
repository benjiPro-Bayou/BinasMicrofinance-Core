-- Piece 1O: other systems and their keys. Another system is an account like a
-- user, so roles, offices, approvals, the review of access and the audit trail
-- work for it as they do for people. It has no password and no phone.

ALTER TABLE access.user_account ADD COLUMN kind text NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'system'));
ALTER TABLE access.user_account ALTER COLUMN phone DROP NOT NULL;
ALTER TABLE access.user_account ADD CHECK (CASE kind WHEN 'person' THEN phone IS NOT NULL ELSE phone IS NULL AND employee_id IS NULL END);

CREATE OR REPLACE FUNCTION access.username_stays() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.username <> OLD.username THEN
        RAISE EXCEPTION 'a user name stays as it is' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NEW.kind <> OLD.kind THEN
        RAISE EXCEPTION 'a system never becomes a person' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;

CREATE TABLE access.system (
    user_id           uuid PRIMARY KEY REFERENCES access.user_account,
    purpose           text NOT NULL CHECK (purpose <> ''),
    -- Knows the key, so never says yes to what the system asks.
    responsible_id    uuid NOT NULL REFERENCES access.user_account CHECK (responsible_id <> user_id),
    networks          text[] NOT NULL, -- none: from everywhere
    requests_a_minute integer NOT NULL CHECK (requests_a_minute BETWEEN 1 AND 6000)
);
GRANT SELECT, INSERT, UPDATE ON access.system TO binas_app;

-- The key is made where it is needed. Only its fingerprint comes here.
CREATE TABLE access.system_key (
    id        uuid PRIMARY KEY,
    user_id   uuid NOT NULL REFERENCES access.system,
    hash      bytea NOT NULL UNIQUE CHECK (octet_length(hash) = 32),
    ends_on   date NOT NULL,
    made_by   uuid NOT NULL REFERENCES access.user_account,
    made_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_at   timestamptz,
    ended_at  timestamptz,
    ended_by  uuid REFERENCES access.user_account,
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((ended_at IS NULL) = (ended_by IS NULL))
);
CREATE INDEX system_key_user ON access.system_key (user_id);
GRANT SELECT ON access.system_key TO binas_app;
GRANT INSERT (id, user_id, hash, ends_on, made_by, change_id) ON access.system_key TO binas_app;
GRANT UPDATE (last_at, ended_at, ended_by) ON access.system_key TO binas_app;

CREATE FUNCTION access.key_ends_once() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.ended_at IS NOT NULL THEN
        RAISE EXCEPTION 'this key was stopped' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER key_ends_once BEFORE UPDATE ON access.system_key
    FOR EACH ROW EXECUTE FUNCTION access.key_ends_once();

-- What each user holds. Whatever its roles say, another system never checks,
-- and has nothing to do with users, rights and the rules for checkers.
CREATE OR REPLACE VIEW access.held AS
    SELECT a.user_id, coalesce(a.office_id, u.office_id) AS office_id, r.id AS role_id, r.offices, r.working_hours, r.known_network,
        r.exports, r.needs_app, x.action,
        CASE WHEN u.kind = 'person' THEN x.level WHEN x.level = 'both' THEN 'make' WHEN x.level = 'check' THEN 'see' ELSE x.level END AS level,
        x.largest, a.starts_on, a.ends_on
    FROM access.user_role a
    JOIN access.user_account u ON u.id = a.user_id
    JOIN access.role r ON r.id = a.role_id AND r.status = 'active'
    JOIN access.role_right x ON x.role_id = r.id
    WHERE u.kind = 'person' OR x.action NOT LIKE 'access.%' AND x.action NOT LIKE 'approvals.%'
    UNION ALL
    SELECT e.user_id, u.office_id, NULL, 'all', false, false, false, false, e.action, 'make', NULL, '-infinity', NULL
    FROM access.emergency e
    JOIN access.user_account u ON u.id = e.user_id AND u.kind = 'person'
    WHERE clock_timestamp() >= e.starts_at AND clock_timestamp() < e.ends_at;
