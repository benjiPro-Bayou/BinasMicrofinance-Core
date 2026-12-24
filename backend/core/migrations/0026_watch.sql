-- Piece 2B: lists of names, for example of sanctions, and who has a name like
-- one of them. Every client is compared at the beginning, and all again when a
-- list changes.

-- Finds texts that are alike, also in a large table. Both are part of
-- PostgreSQL.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA platform;
CREATE EXTENSION IF NOT EXISTS btree_gin WITH SCHEMA platform;

CREATE SCHEMA watch;
GRANT USAGE ON SCHEMA watch TO binas_app;

CREATE TABLE watch.list (
    id      uuid PRIMARY KEY,
    name    text NOT NULL,
    kind    text NOT NULL CHECK (kind IN ('sanctions', 'public_office', 'own')),
    needed  boolean NOT NULL, -- nobody becomes a client while it has no names
    status  text NOT NULL CHECK (status IN ('active', 'closed')),
    load_id uuid,             -- the file in use
    version integer NOT NULL
);
CREATE UNIQUE INDEX list_name ON watch.list (lower(name));
GRANT SELECT, INSERT, UPDATE (name, kind, needed, status, load_id, version) ON watch.list TO binas_app;

-- A file that was read, and how many names it changes.
CREATE TABLE watch.load (
    id        uuid PRIMARY KEY,
    list_id   uuid NOT NULL REFERENCES watch.list,
    after_id  uuid REFERENCES watch.load, -- the file in use when this one was read
    file_name text NOT NULL,
    hash      bytea NOT NULL CHECK (length(hash) = 32),
    names     integer NOT NULL,
    added     integer NOT NULL,
    changed   integer NOT NULL,
    removed   integer NOT NULL,
    skipped   integer NOT NULL, -- rows without a name in Latin letters
    user_id   uuid NOT NULL,
    read_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    used_at   timestamptz,
    change_id uuid REFERENCES platform.change,
    CHECK ((used_at IS NULL) = (change_id IS NULL))
);
CREATE INDEX load_list ON watch.load (list_id, id);
GRANT SELECT, INSERT (id, list_id, after_id, file_name, hash, names, added, changed, removed, skipped, user_id), UPDATE (used_at, change_id) ON watch.load TO binas_app;
ALTER TABLE watch.list ADD FOREIGN KEY (load_id) REFERENCES watch.load;

-- One person or company, as one file told it. It stays when it leaves the
-- list, because somebody was once compared with it.
CREATE TABLE watch.name (
    id       uuid PRIMARY KEY DEFAULT uuidv7(),
    list_id  uuid NOT NULL REFERENCES watch.list,
    key      text NOT NULL,  -- the number that the list gives, or the name
    content  jsonb NOT NULL,
    load_id  uuid NOT NULL REFERENCES watch.load,
    until_id uuid REFERENCES watch.load, -- the first file without it
    UNIQUE NULLS NOT DISTINCT (list_id, key, until_id)
);
GRANT SELECT, INSERT (id, list_id, key, content, load_id), UPDATE (until_id) ON watch.name TO binas_app;

-- What a file that is not in use yet would change.
CREATE TABLE watch.planned (
    load_id uuid NOT NULL REFERENCES watch.load,
    key     text NOT NULL,
    content jsonb, -- nothing: the name leaves the list
    is_new  boolean NOT NULL,
    PRIMARY KEY (load_id, key),
    CHECK (content IS NOT NULL OR NOT is_new)
);
GRANT SELECT, INSERT, DELETE ON watch.planned TO binas_app;

-- Every way to write a name that is in use now.
CREATE TABLE watch.spelling (
    name_id uuid NOT NULL REFERENCES watch.name,
    normal  text NOT NULL,
    sound   text NOT NULL,
    fresh   boolean NOT NULL, -- not all clients were compared with it yet
    PRIMARY KEY (name_id, normal)
);
CREATE INDEX spelling_sound ON watch.spelling USING gin (sound platform.gin_trgm_ops);
CREATE INDEX spelling_fresh ON watch.spelling USING gin (sound platform.gin_trgm_ops) WHERE fresh;
GRANT SELECT, INSERT, UPDATE (fresh), DELETE ON watch.spelling TO binas_app;

CREATE TABLE watch.rule (
    version   integer PRIMARY KEY,
    least     integer NOT NULL CHECK (least BETWEEN 70 AND 100), -- percent
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON watch.rule TO binas_app;

-- All clients are compared with the fresh names. Only the last one can be open.
CREATE TABLE watch.round (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    after_id   uuid,             -- the last client that was compared
    checked    bigint NOT NULL DEFAULT 0,
    ended_at   timestamptz,
    complete   boolean NOT NULL DEFAULT false -- false: a newer list came before the end
);
CREATE UNIQUE INDEX round_open ON watch.round ((true)) WHERE ended_at IS NULL;
GRANT SELECT, INSERT (id), UPDATE (after_id, checked, ended_at, complete) ON watch.round TO binas_app;

-- Somebody has a name like one on a list. Only the compliance office reads it.
CREATE TABLE watch.hit (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    record_id   uuid NOT NULL,   -- the client
    part_id     uuid,            -- an owner of the company
    office_id   uuid NOT NULL,   -- of the client
    name        text NOT NULL,   -- as it was compared
    born_on     date,
    country     text,
    name_id     uuid NOT NULL REFERENCES watch.name,
    percent     integer NOT NULL,
    differs     text[] NOT NULL,
    state       text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'cleared', 'confirmed')),
    found_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    told_at     timestamptz,     -- when the compliance office heard of it
    decided_by  uuid,
    decided_at  timestamptz,
    reason      text,
    change_id   uuid REFERENCES platform.change, -- the decision
    CHECK ((state = 'open') = (change_id IS NULL)),
    CHECK ((state = 'open') = (decided_at IS NULL) AND (state = 'open') = (reason IS NULL))
);
CREATE UNIQUE INDEX hit_open ON watch.hit (record_id, part_id, name_id) NULLS NOT DISTINCT WHERE state = 'open';
CREATE INDEX hit_record ON watch.hit (record_id);
CREATE INDEX hit_state ON watch.hit (state, id);
CREATE INDEX hit_untold ON watch.hit (id) WHERE told_at IS NULL;
GRANT SELECT, INSERT (id, record_id, part_id, office_id, name, born_on, country, name_id, percent, differs),
    UPDATE (office_id, record_id, state, told_at, decided_by, decided_at, reason, change_id) ON watch.hit TO binas_app;

CREATE FUNCTION watch.decided_stays() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF (NEW.state, NEW.reason, NEW.change_id) IS DISTINCT FROM (OLD.state, OLD.reason, OLD.change_id) THEN
        RAISE EXCEPTION 'this name was looked at already' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER decided_stays BEFORE UPDATE ON watch.hit FOR EACH ROW WHEN (OLD.state <> 'open') EXECUTE FUNCTION watch.decided_stays();
CREATE TRIGGER refuse_delete BEFORE DELETE ON watch.hit FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
