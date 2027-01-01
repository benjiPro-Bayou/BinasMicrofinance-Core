-- Piece 3J: online banking. It is a door of its own beside the phone: a client
-- has at most one of each. A browser has no key that it keeps, so each sign in
-- needs a password and a code. All that counts for a phone counts for it too:
-- it waits for a proof, staff can block it, and its uses are written down.

ALTER TABLE devices.phone DROP CONSTRAINT phone_system_check, DROP CONSTRAINT phone_check,
    ADD CONSTRAINT phone_system_check CHECK (system IN ('android', 'ios', 'web')),
    ADD CONSTRAINT phone_check CHECK (CASE WHEN erased_at IS NOT NULL THEN public_key IS NULL WHEN system = 'web' THEN public_key IS NULL ELSE public_key IS NOT NULL END);

ALTER TABLE devices.registration DROP CONSTRAINT registration_kind_check,
    ADD CONSTRAINT registration_kind_check CHECK (kind IN ('join', 'new_phone', 'web'));
DROP INDEX devices.registration_one;
CREATE UNIQUE INDEX registration_one ON devices.registration (client_id, (kind = 'web')) WHERE state = 'active';

-- Who uses only online banking has no PIN.
ALTER TABLE devices.access ALTER COLUMN pin DROP NOT NULL;

-- web_join: has no access yet. web: knows user name and password, and opens
-- online banking for the first time. web_in: signs in.
ALTER TABLE devices.attempt DROP CONSTRAINT attempt_kind_check,
    ADD CONSTRAINT attempt_kind_check CHECK (kind IN ('join', 'new_phone', 'pin', 'password', 'web_join', 'web', 'web_in'));

-- A wrong try before anybody was let in belongs to no phone.
ALTER TABLE devices.use ALTER COLUMN phone_id DROP NOT NULL;

-- The app that makes codes, such as Google Authenticator. Without one the code
-- comes by SMS.
CREATE TABLE devices.authenticator (
    client_id uuid PRIMARY KEY,
    app       bytea,       -- its key, closed
    waiting   bytea,       -- a new one that was not proved yet
    step      bigint NOT NULL DEFAULT 0, -- of the last code, so that none works twice
    linked_at timestamptz,
    wrong     integer NOT NULL DEFAULT 0,
    until     timestamptz  -- locked
);
GRANT SELECT, INSERT, DELETE, UPDATE (app, waiting, step, linked_at, wrong, until) ON devices.authenticator TO binas_app;

-- For who lost the phone. Each works once.
CREATE TABLE devices.recovery_code (
    client_id uuid NOT NULL,
    hash      bytea NOT NULL,
    used_at   timestamptz,
    PRIMARY KEY (client_id, hash)
);
GRANT SELECT, INSERT, DELETE, UPDATE (used_at) ON devices.recovery_code TO binas_app;
