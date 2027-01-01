-- Piece 3D: the phones of clients. A phone is known by a key that it made
-- itself and never gives away; its number alone opens nothing. A client uses
-- one phone at a time.

CREATE SCHEMA devices;
GRANT USAGE ON SCHEMA devices TO binas_app;

CREATE TABLE devices.rule (
    one            boolean PRIMARY KEY DEFAULT true CHECK (one),
    clients        integer NOT NULL CHECK (clients BETWEEN 1 AND 50),       -- on one phone
    branch_only    boolean NOT NULL,                                        -- a new phone is proved only at a branch
    day_most       platform.amount NOT NULL CHECK (day_most >= 0),          -- in the base currency
    lower_days     integer NOT NULL CHECK (lower_days BETWEEN 0 AND 60),
    changed_system text NOT NULL CHECK (changed_system IN ('refuse', 'lower', 'alert')),
    changed_app    text NOT NULL CHECK (changed_app IN ('refuse', 'alert')),
    oldest_app     text NOT NULL CHECK (oldest_app ~ '^[0-9]{1,4}(\.[0-9]{1,4}){0,2}$'),
    keep_months    integer NOT NULL CHECK (keep_months BETWEEN 1 AND 120),
    version        integer NOT NULL CHECK (version > 0),
    change_id      uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (clients, branch_only, day_most, lower_days, changed_system, changed_app, oldest_app, keep_months, version, change_id) ON devices.rule TO binas_app;

-- Never the number of the telephone itself (IMEI), contacts or other apps.
-- Long after the last client left it, only the number stays, because payments
-- name it.
CREATE TABLE devices.phone (
    id             uuid PRIMARY KEY,
    number         text NOT NULL CONSTRAINT phone_number UNIQUE CHECK (number ~ '^BC-[0-9A-Z]{12}$'),
    public_key     bytea CONSTRAINT phone_key UNIQUE,
    hint           bytea,  -- of an app that was installed again; helps people, opens nothing
    model          text CHECK (length(model) BETWEEN 1 AND 80),
    system         text CHECK (system IN ('android', 'ios')),
    system_version text CHECK (length(system_version) BETWEEN 1 AND 40),
    app_version    text CHECK (length(app_version) BETWEEN 1 AND 40),
    changed_system boolean NOT NULL DEFAULT false,
    changed_app    boolean NOT NULL DEFAULT false,
    first_at       timestamptz NOT NULL DEFAULT now(),
    last_at        timestamptz NOT NULL DEFAULT now(),
    erased_at      timestamptz,
    CHECK ((erased_at IS NULL) = (public_key IS NOT NULL)),
    CHECK (erased_at IS NULL OR (model IS NULL AND hint IS NULL AND system IS NULL AND system_version IS NULL AND app_version IS NULL))
);
CREATE INDEX phone_hint ON devices.phone (hint) WHERE hint IS NOT NULL;
CREATE INDEX phone_end ON devices.phone (right(number, 4));
CREATE INDEX phone_kept ON devices.phone (last_at) WHERE erased_at IS NULL;
GRANT SELECT, INSERT, UPDATE (public_key, hint, model, system, system_version, app_version, changed_system, changed_app, last_at, erased_at) ON devices.phone TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON devices.phone FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- How a client signs in. Password and PIN are kept only in their slow form,
-- mixed with a key of the Vault.
CREATE TABLE devices.access (
    client_id      uuid PRIMARY KEY,
    username       text NOT NULL CONSTRAINT access_username UNIQUE CHECK (username = lower(username) AND length(username) BETWEEN 4 AND 40),
    password       text NOT NULL,
    pin            text NOT NULL,
    password_wrong integer NOT NULL DEFAULT 0,
    password_until timestamptz,
    pin_wrong      integer NOT NULL DEFAULT 0,
    pin_until      timestamptz,
    pin_locks      integer NOT NULL DEFAULT 0, -- one after the other
    set_at         timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, DELETE, UPDATE (client_id, username, password, pin, password_wrong, password_until, pin_wrong, pin_until, pin_locks, set_at) ON devices.access TO binas_app;

CREATE TABLE devices.registration (
    id            uuid PRIMARY KEY,
    phone_id      uuid NOT NULL REFERENCES devices.phone,
    client_id     uuid NOT NULL,
    office_id     uuid NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('join', 'new_phone')),
    state         text NOT NULL CHECK (state IN ('started', 'waiting', 'active', 'blocked', 'removed', 'refused')),
    proof         text CHECK (proof IN ('old_phone', 'papers', 'branch')),
    files         uuid[] NOT NULL DEFAULT '{}',
    crowded       boolean NOT NULL DEFAULT false, -- more clients on the phone than the rule allows
    visit         boolean NOT NULL DEFAULT false, -- the client was asked to come to a branch
    started_at    timestamptz NOT NULL DEFAULT now(),
    active_at     timestamptz,
    ended_at      timestamptz,
    lower_until   date,           -- the last day of the lower limit
    reason        text CHECK (reason IN ('lost', 'stolen', 'sold', 'not_me', 'fraud', 'by_client', 'replaced', 'old_phone_said_no', 'not_finished', 'decided', 'reset', 'joined')),
    checked_by    text CHECK (checked_by IN ('questions', 'id_at_branch')),
    note          text CHECK (length(note) BETWEEN 1 AND 300),
    decided_by    uuid,           -- the user who let it in or opened it again
    version       integer NOT NULL CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK (state <> 'active' OR active_at IS NOT NULL),
    CHECK (state NOT IN ('blocked', 'removed', 'refused') OR (ended_at IS NOT NULL AND reason IS NOT NULL))
);
CREATE UNIQUE INDEX registration_one ON devices.registration (client_id) WHERE state = 'active';
CREATE INDEX registration_client ON devices.registration (client_id, id DESC);
CREATE INDEX registration_phone ON devices.registration (phone_id, id DESC);
CREATE INDEX registration_state ON devices.registration (state, id DESC);
CREATE INDEX registration_started ON devices.registration (started_at);
GRANT SELECT, INSERT, UPDATE (client_id, office_id, state, proof, files, crowded, visit, active_at, ended_at, lower_until, reason, checked_by, note, decided_by, version, change_id) ON devices.registration TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON devices.registration FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What a phone signs, once. Only a hash is kept.
CREATE TABLE devices.challenge (
    hash    bytea PRIMARY KEY,
    ends_at timestamptz NOT NULL
);
CREATE INDEX challenge_ends ON devices.challenge (ends_at);
GRANT SELECT, INSERT, DELETE ON devices.challenge TO binas_app;

-- Somebody who joins, comes with a new phone or forgot a secret, step by step.
CREATE TABLE devices.attempt (
    id              uuid PRIMARY KEY,
    token           bytea NOT NULL CONSTRAINT attempt_token UNIQUE,
    kind            text NOT NULL CHECK (kind IN ('join', 'new_phone', 'pin', 'password')),
    step            text NOT NULL CHECK (step IN ('code', 'pin', 'password', 'proof', 'waiting', 'done', 'refused')),
    client_id       uuid NOT NULL,
    phone_id        uuid NOT NULL REFERENCES devices.phone,
    registration_id uuid REFERENCES devices.registration,
    username        text,
    password        text,
    pin             text,
    code_wrong      integer NOT NULL DEFAULT 0,
    started_at      timestamptz NOT NULL DEFAULT now(),
    ends_at         timestamptz NOT NULL
);
CREATE INDEX attempt_registration ON devices.attempt (registration_id) WHERE registration_id IS NOT NULL;
CREATE INDEX attempt_ends ON devices.attempt (ends_at);
GRANT SELECT, INSERT, DELETE, UPDATE (client_id, step, registration_id, password, pin, code_wrong, ends_at) ON devices.attempt TO binas_app;

-- Asked on the phone in use when another one wants to come in.
CREATE TABLE devices.question (
    id              uuid PRIMARY KEY,
    registration_id uuid NOT NULL CONSTRAINT question_once UNIQUE REFERENCES devices.registration, -- the new one
    asked_id        uuid NOT NULL REFERENCES devices.registration,                                -- the one in use
    number          integer NOT NULL CHECK (number BETWEEN 10 AND 99),                            -- shown on both
    answer          text CHECK (answer IN ('yes', 'no')),
    asked_at        timestamptz NOT NULL DEFAULT now(),
    yes_until       timestamptz NOT NULL,
    answered_at     timestamptz
);
CREATE INDEX question_asked ON devices.question (asked_id) WHERE answer IS NULL;
GRANT SELECT, INSERT, UPDATE (answer, answered_at, yes_until) ON devices.question TO binas_app;

CREATE TABLE devices.session (
    id              uuid PRIMARY KEY,
    token           bytea NOT NULL CONSTRAINT session_token UNIQUE,
    registration_id uuid NOT NULL REFERENCES devices.registration,
    started_at      timestamptz NOT NULL DEFAULT now(),
    last_at         timestamptz NOT NULL DEFAULT now(),
    ends_at         timestamptz NOT NULL,
    ended_at        timestamptz
);
CREATE INDEX session_registration ON devices.session (registration_id) WHERE ended_at IS NULL;
CREATE INDEX session_ends ON devices.session (ends_at);
GRANT SELECT, INSERT, DELETE, UPDATE (last_at, ended_at) ON devices.session TO binas_app;

-- What was done with which phone. It stays when the phone is gone.
CREATE TABLE devices.use (
    id              uuid PRIMARY KEY,
    phone_id        uuid NOT NULL REFERENCES devices.phone,
    registration_id uuid REFERENCES devices.registration,
    client_id       uuid,
    what            text NOT NULL CHECK (what IN ('join', 'new_phone', 'sign_in', 'sign_out', 'change', 'payment', 'answer', 'forgot')),
    result          text NOT NULL CHECK (result IN ('done', 'wrong', 'locked', 'refused')),
    text            text CHECK (length(text) BETWEEN 1 AND 200),
    amount          platform.amount,
    currency        text,
    change_id       uuid REFERENCES platform.change,
    origin          text CHECK (length(origin) <= 100),
    at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((amount IS NULL) = (currency IS NULL))
);
CREATE INDEX use_registration ON devices.use (registration_id, id DESC);
CREATE INDEX use_phone ON devices.use (phone_id, id DESC);
CREATE INDEX use_client ON devices.use (client_id, id DESC);
CREATE UNIQUE INDEX use_change ON devices.use (change_id) WHERE change_id IS NOT NULL;
GRANT SELECT, INSERT ON devices.use TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON devices.use FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE devices.alert (
    id              uuid PRIMARY KEY,
    kind            text NOT NULL CHECK (kind IN ('many_clients', 'changed_system', 'changed_app', 'stopped_by_client', 'pin_locked')),
    phone_id        uuid NOT NULL REFERENCES devices.phone,
    registration_id uuid REFERENCES devices.registration,
    client_id       uuid,
    office_id       uuid,
    happened        text NOT NULL CHECK (happened IN ('waits', 'refused', 'lower_limit', 'nothing', 'locked')),
    at              timestamptz NOT NULL DEFAULT now(),
    looked_at       timestamptz,
    looked_by       uuid,
    note            text CHECK (length(note) BETWEEN 1 AND 300),
    CHECK ((looked_at IS NULL) = (looked_by IS NULL))
);
-- The same thing on the same phone is told once until somebody looked at it.
CREATE UNIQUE INDEX alert_open ON devices.alert (phone_id, kind, coalesce(registration_id, '00000000-0000-0000-0000-000000000000')) WHERE looked_at IS NULL;
CREATE INDEX alert_last ON devices.alert (id DESC);
GRANT SELECT, INSERT, UPDATE (looked_at, looked_by, note) ON devices.alert TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON devices.alert FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
