-- Piece 1F: the users of the staff portals and how they sign in.

CREATE TABLE access.user_account (
    id               uuid PRIMARY KEY,
    -- Never changed and never given to somebody else, because the audit trail
    -- shows it for ten years.
    username         text NOT NULL UNIQUE CHECK (username ~ '^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$'),
    first_name       text NOT NULL CHECK (first_name <> ''),
    last_name        text NOT NULL CHECK (last_name <> ''),
    email            text NOT NULL,
    office_id        uuid NOT NULL,
    employee_id      uuid UNIQUE,
    language         text NOT NULL,
    phone            bytea NOT NULL, -- sealed
    phone_changed_at timestamptz,    -- nothing for the first number
    administrator    boolean NOT NULL,
    needs_app        boolean NOT NULL,
    starts_on        date NOT NULL,
    ends_on          date CHECK (ends_on >= starts_on),
    status           text NOT NULL CHECK (status IN ('active', 'disabled')),
    version          integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id        uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX user_account_name ON access.user_account (lower(first_name || ' ' || last_name), id);
CREATE INDEX user_account_office ON access.user_account (office_id);
GRANT SELECT, INSERT, UPDATE ON access.user_account TO binas_app;

CREATE FUNCTION access.username_stays() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.username <> OLD.username THEN
        RAISE EXCEPTION 'a user name stays as it is' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER username_stays BEFORE UPDATE ON access.user_account
    FOR EACH ROW EXECUTE FUNCTION access.username_stays();

-- What proves who somebody is. It changes at a sign in, so it stands apart
-- from the account, whose version must not move then.
CREATE TABLE access.proof (
    user_id         uuid PRIMARY KEY REFERENCES access.user_account,
    password        text,        -- a slow one-way form, mixed with a key from the Vault
    password_set_at timestamptz,
    app             bytea,       -- sealed key of the linked authenticator app
    app_linked_at   timestamptz,
    app_waiting     bytea,       -- sealed key that is not proved yet
    app_step        bigint NOT NULL DEFAULT 0, -- each code of the app works once
    wrong           smallint NOT NULL DEFAULT 0,
    locked_until    timestamptz,
    signed_in_at    timestamptz, -- the last time
    CHECK ((app IS NULL) = (app_linked_at IS NULL)),
    CHECK ((password IS NULL) = (password_set_at IS NULL))
) WITH (fillfactor = 80);
GRANT SELECT, INSERT, UPDATE ON access.proof TO binas_app;

CREATE TABLE access.old_password (
    user_id  uuid NOT NULL REFERENCES access.user_account,
    set_at   timestamptz NOT NULL,
    password text NOT NULL,
    PRIMARY KEY (user_id, set_at)
);
GRANT SELECT, INSERT, DELETE ON access.old_password TO binas_app;

CREATE TABLE access.recovery_code (
    user_id uuid NOT NULL REFERENCES access.user_account,
    hash    bytea NOT NULL CHECK (octet_length(hash) = 32),
    made_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    used_at timestamptz,
    PRIMARY KEY (user_id, hash)
);
GRANT SELECT, INSERT, DELETE ON access.recovery_code TO binas_app;
GRANT UPDATE (used_at) ON access.recovery_code TO binas_app;

-- Browsers a user has signed in with. The first use of another one is told.
CREATE TABLE access.known_device (
    user_id  uuid NOT NULL REFERENCES access.user_account,
    hash     bytea NOT NULL CHECK (octet_length(hash) = 32),
    first_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (user_id, hash)
);
GRANT SELECT, INSERT, UPDATE ON access.known_device TO binas_app;

-- A session. The browser holds the secret, this table only its hash.
CREATE TABLE access.session (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES access.user_account,
    hash       bytea NOT NULL CHECK (octet_length(hash) = 32),
    -- code: only the password was right. setup: something of the own account
    -- comes first. open: signed in.
    step       text NOT NULL CHECK (step IN ('code', 'setup', 'open')),
    origin     text NOT NULL,
    device     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    ends_at    timestamptz NOT NULL,
    ended_at   timestamptz,
    ended_why  text CHECK (ended_why IN ('signed_out', 'signed_in_again', 'too_many', 'password', 'reset', 'app', 'phone', 'administrator', 'disabled')),
    CHECK ((ended_at IS NULL) = (ended_why IS NULL))
) PARTITION BY RANGE (id);
CREATE INDEX session_of_user ON access.session (user_id) WHERE ended_at IS NULL;
INSERT INTO platform.split_table VALUES ('access.session', 'week', 90, 30);
GRANT SELECT, INSERT ON access.session TO binas_app;
GRANT UPDATE (hash, step, last_at, ends_at, ended_at, ended_why) ON access.session TO binas_app;

CREATE FUNCTION access.session_ends_once() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.ended_at IS NOT NULL THEN
        RAISE EXCEPTION 'this session is over' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER session_ends_once BEFORE UPDATE ON access.session
    FOR EACH ROW EXECUTE FUNCTION access.session_ends_once();

-- Every try to sign in, kept two years.
CREATE TABLE access.sign_in_try (
    id      uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id uuid, -- nothing when the user name does not exist
    -- Such a name is only kept as a keyed hash: people type their password
    -- into this field now and then.
    unknown bytea CHECK (octet_length(unknown) = 32),
    at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    origin  text NOT NULL,
    device  text NOT NULL,
    result  text NOT NULL CHECK (result IN ('signed_in', 'wrong_password', 'wrong_code', 'locked', 'refused', 'asked_code')),
    CHECK ((user_id IS NULL) = (unknown IS NOT NULL))
) PARTITION BY RANGE (id);
CREATE INDEX sign_in_try_user ON access.sign_in_try (user_id, id DESC);
CREATE INDEX sign_in_try_wrong ON access.sign_in_try (origin, id) WHERE result <> 'signed_in';
CREATE INDEX sign_in_try_unknown ON access.sign_in_try (unknown, id) WHERE unknown IS NOT NULL;
INSERT INTO platform.split_table VALUES ('access.sign_in_try', 'month', 730, 365);
GRANT SELECT ON access.sign_in_try TO binas_app;
GRANT INSERT (user_id, unknown, origin, device, result) ON access.sign_in_try TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON access.sign_in_try
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- An alert goes out once, however many servers notice it.
CREATE TABLE access.alert_sent (
    about   text PRIMARY KEY,
    sent_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT (about) ON access.alert_sent TO binas_app;

CREATE TABLE access.security_setting (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    rules     jsonb NOT NULL,
    version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE ON access.security_setting TO binas_app;

SELECT platform.add_parts(120);
