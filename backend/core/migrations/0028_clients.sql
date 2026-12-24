-- Piece 2B: clients. A person, a company, a group and a center are all clients:
-- each has a number, an office and later accounts.

CREATE SCHEMA clients;
GRANT USAGE ON SCHEMA clients TO binas_app;

CREATE TABLE clients.client (
    id            uuid PRIMARY KEY,
    kind          text NOT NULL CHECK (kind IN ('person', 'company', 'group', 'center')),
    number        text NOT NULL,       -- the module numbers makes sure that it is there once
    office_id     uuid NOT NULL,
    staff_id      uuid,                -- who looks after the client
    status        text NOT NULL CHECK (status IN ('pending', 'active', 'closed', 'rejected', 'withdrawn', 'merged')),
    reason        text,                -- of the status
    name          text NOT NULL,
    normal        text NOT NULL,       -- to search: small letters without marks
    local_normal  text,                -- the same for the name in its own letters
    born_on       date,
    mobile        bytea,               -- sealed
    mobile_search bytea,
    email         bytea,               -- sealed
    details       jsonb NOT NULL CHECK (jsonb_typeof(details) = 'object'),
    level         smallint NOT NULL CHECK (level BETWEEN 0 AND 3),
    risk          text CHECK (risk IN ('low', 'medium', 'high')),
    risk_reasons  text[] NOT NULL DEFAULT '{}',
    risk_by_hand  text,                -- the reason of the person who set it
    public_office boolean NOT NULL DEFAULT false,
    alike         boolean NOT NULL DEFAULT false, -- a name like one on a list, found to be somebody else
    looked_on     date,                -- when the data were checked last
    check_on      date,                -- when they must be checked again
    paper_until   date,                -- the first end of a paper in use
    registered_on date NOT NULL,
    active_on     date,
    closed_on     date,
    merged_into   uuid REFERENCES clients.client,
    version       integer NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((status = 'merged') = (merged_into IS NOT NULL)),
    CHECK (status <> 'active' OR active_on IS NOT NULL),
    CHECK ((mobile IS NULL) = (mobile_search IS NULL)),
    CHECK ((risk IS NULL) = (kind IN ('group', 'center')))
);
CREATE INDEX client_office ON clients.client (office_id, normal, id);
CREATE INDEX client_name ON clients.client (normal, id);
-- One text with both names: the index then joins the words of a search by
-- itself, which is ten times faster than one question for each word. The space
-- in front lets a short word look for the beginning of a name.
CREATE INDEX client_words ON clients.client USING gin ((' ' || normal || coalesce(' ' || local_normal, '')) platform.gin_trgm_ops);
CREATE INDEX client_born ON clients.client (born_on) WHERE born_on IS NOT NULL;
CREATE INDEX client_mobile ON clients.client (mobile_search) WHERE mobile_search IS NOT NULL;
CREATE INDEX client_staff ON clients.client (staff_id, normal, id) WHERE staff_id IS NOT NULL;
CREATE INDEX client_pending ON clients.client (id) WHERE status = 'pending';
CREATE INDEX client_over ON clients.client (status, normal, id) WHERE status NOT IN ('pending', 'active');
CREATE INDEX client_new ON clients.client (active_on, office_id) WHERE status = 'active';
CREATE INDEX client_check ON clients.client (check_on) WHERE status = 'active' AND check_on IS NOT NULL;
CREATE INDEX client_paper ON clients.client (paper_until) WHERE status = 'active' AND paper_until IS NOT NULL;
CREATE INDEX client_public ON clients.client (normal, id) WHERE public_office;
CREATE INDEX client_risk ON clients.client (risk, normal, id) WHERE risk IN ('medium', 'high');
CREATE INDEX client_merged ON clients.client (merged_into) WHERE merged_into IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (office_id, staff_id, status, reason, name, normal, local_normal, born_on, mobile, mobile_search, email, details, level, risk, risk_reasons,
    risk_by_hand, public_office, alike, looked_on, check_on, paper_until, active_on, closed_on, merged_into, version, change_id) ON clients.client TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON clients.client FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- How many there are, so that nobody counts millions for a first page.
CREATE TABLE clients.total (
    office_id uuid NOT NULL,
    kind      text NOT NULL,
    status    text NOT NULL,
    clients   bigint NOT NULL,
    PRIMARY KEY (office_id, kind, status)
);
GRANT SELECT ON clients.total TO binas_app;

CREATE FUNCTION clients.count_total() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.office_id, NEW.kind, NEW.status) = (OLD.office_id, OLD.kind, OLD.status) THEN
            RETURN NULL;
        END IF;
        UPDATE clients.total SET clients = clients - 1 WHERE office_id = OLD.office_id AND kind = OLD.kind AND status = OLD.status;
    END IF;
    INSERT INTO clients.total AS t VALUES (NEW.office_id, NEW.kind, NEW.status, 1)
    ON CONFLICT (office_id, kind, status) DO UPDATE SET clients = t.clients + 1;
    RETURN NULL;
END $$;
CREATE TRIGGER count_total AFTER INSERT OR UPDATE ON clients.client FOR EACH ROW EXECUTE FUNCTION clients.count_total();

-- Papers, photos and signatures. A replaced one stays, marked as old.
CREATE TABLE clients.paper (
    id            uuid PRIMARY KEY,
    client_id     uuid NOT NULL REFERENCES clients.client,
    kind          text NOT NULL CHECK (kind IN ('identity', 'photo', 'signature', 'address', 'income', 'other')),
    type          text,   -- of an identity, for example Passport
    number        bytea,  -- sealed
    number_search bytea,
    country       text,
    issued_on     date,
    valid_until   date,
    note          text,
    files         uuid[] NOT NULL,
    status        text NOT NULL CHECK (status IN ('active', 'old')),
    added_on      date NOT NULL,
    version       integer NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((kind = 'identity') = (type IS NOT NULL)),
    CHECK ((number IS NULL) = (number_search IS NULL))
);
CREATE INDEX paper_client ON clients.paper (client_id, id);
CREATE INDEX paper_number ON clients.paper (number_search) WHERE number_search IS NOT NULL;
CREATE UNIQUE INDEX paper_one ON clients.paper (client_id, kind) WHERE status = 'active' AND kind IN ('photo', 'signature');
GRANT SELECT, INSERT, UPDATE (client_id, type, number, number_search, country, issued_on, valid_until, note, files, status, version, change_id) ON clients.paper TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON clients.paper FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE clients.note (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id uuid NOT NULL REFERENCES clients.client,
    text      text NOT NULL,
    user_id   uuid NOT NULL,
    at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX note_client ON clients.note (client_id, id);
GRANT SELECT, INSERT (client_id, text, user_id, change_id), UPDATE (client_id) ON clients.note TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON clients.note FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Who looked after a client, and which office, from when to when.
CREATE TABLE clients.period (
    client_id uuid NOT NULL REFERENCES clients.client,
    what      text NOT NULL CHECK (what IN ('staff', 'office')),
    value_id  uuid, -- nothing: nobody
    from_on   date NOT NULL,
    until_on  date,
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (client_id, what, change_id)
);
CREATE UNIQUE INDEX period_now ON clients.period (client_id, what) WHERE until_on IS NULL;
GRANT SELECT, INSERT, UPDATE (until_on) ON clients.period TO binas_app;

-- The rules for levels and for the risk. A version never changes.
CREATE TABLE clients.rule (
    name      text NOT NULL CHECK (name IN ('clients', 'risk')),
    version   integer NOT NULL,
    content   jsonb NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (name, version)
);
GRANT SELECT, INSERT ON clients.rule TO binas_app;

-- After new rules every client gets level and risk again, some at a time.
CREATE TABLE clients.rework (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    after_id   uuid,
    changed    bigint NOT NULL DEFAULT 0,
    ended_at   timestamptz
);
CREATE UNIQUE INDEX rework_open ON clients.rework ((true)) WHERE ended_at IS NULL;
GRANT SELECT, INSERT (id), UPDATE (after_id, changed, ended_at) ON clients.rework TO binas_app;
