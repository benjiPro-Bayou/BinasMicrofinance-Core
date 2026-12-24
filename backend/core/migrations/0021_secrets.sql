-- Piece 1P: the screen "Secrets vault". No password and no key is here, only
-- the place in the Vault where the one in use is, and who changed it when.

CREATE SCHEMA secrets;
GRANT USAGE ON SCHEMA secrets TO binas_app;

-- A value goes from the form straight into a place of its own in the Vault.
-- It does nothing there until a change of the secret points to it.
CREATE TABLE secrets.value (
    place   text PRIMARY KEY CHECK (length(place) BETWEEN 1 AND 200),
    secret  text NOT NULL,
    put_by  uuid, -- nobody here for one that came from the server itself
    put_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    gone_at timestamptz -- taken out of the Vault
);
CREATE INDEX value_there ON secrets.value (secret) WHERE gone_at IS NULL;
GRANT SELECT, INSERT (place, secret, put_by, put_at), UPDATE (gone_at) ON secrets.value TO binas_app;

CREATE TABLE secrets.secret (
    name           text PRIMARY KEY CHECK (name ~ '^[a-z][a-z0-9_-]{1,60}$'),
    place          text NOT NULL,
    previous       text,
    previous_until timestamptz,
    every_days     integer NOT NULL CHECK (every_days BETWEEN 1 AND 730),
    reason         text NOT NULL CHECK (reason IN ('planned', 'known', 'asked')),
    changed_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    changed_by     uuid,
    change_id      uuid NOT NULL REFERENCES platform.change,
    version        integer NOT NULL CHECK (version > 0),
    CHECK ((previous IS NULL) = (previous_until IS NULL))
);
GRANT SELECT, INSERT, UPDATE ON secrets.secret TO binas_app;

-- What the Vault itself must do after an approval. It cannot be undone with a
-- transaction, so the background work does it, once the approval is saved.
CREATE TABLE secrets.work (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    what      text NOT NULL CHECK (what IN ('door', 'key')),
    name      text NOT NULL,
    step      integer NOT NULL DEFAULT 0,
    change_id uuid NOT NULL REFERENCES platform.change,
    asked_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    done_at   timestamptz
);
CREATE UNIQUE INDEX work_once ON secrets.work (what, name) WHERE done_at IS NULL;
GRANT SELECT, INSERT (what, name, change_id), UPDATE (step, done_at) ON secrets.work TO binas_app;
