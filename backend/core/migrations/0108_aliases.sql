-- Piece 3C: short names for accounts, more numbers that pay into one account,
-- and names that only the client sees.

CREATE SCHEMA aliases;
GRANT USAGE ON SCHEMA aliases TO binas_app;

CREATE TABLE aliases.rule (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    content   jsonb NOT NULL,
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (content, version, change_id) ON aliases.rule TO binas_app;

-- search finds an alias without opening it. Only a chosen name, a merchant
-- number and a QR code are no personal data and stand in text; the others are
-- sealed, and shown says a little of them.
CREATE TABLE aliases.alias (
    id           uuid PRIMARY KEY,
    kind         text NOT NULL CHECK (kind IN ('phone', 'name', 'email', 'national_id', 'merchant', 'qr')),
    search       bytea NOT NULL,
    shown        text NOT NULL CHECK (length(shown) BETWEEN 1 AND 200),
    sealed       bytea,
    client_id    uuid NOT NULL,
    office_id    uuid NOT NULL,
    state        text NOT NULL CHECK (state IN ('waiting', 'active', 'paused', 'deleted')),
    proved       boolean NOT NULL,
    reason       text CHECK (length(reason) BETWEEN 1 AND 300),
    paused_until date,           -- the client cannot open it again before this day
    wide         boolean NOT NULL,   -- the client agrees that other banks find it
    wide_at      timestamptz,        -- and since when
    made_at      timestamptz NOT NULL DEFAULT now(),
    deleted_on   date,
    version      integer NOT NULL CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    CHECK (state <> 'active' OR proved),
    CHECK ((state = 'deleted') = (deleted_on IS NOT NULL)),
    CHECK (wide = (wide_at IS NOT NULL)),
    CHECK ((sealed IS NULL) = (kind IN ('name', 'merchant', 'qr')))
);
-- Whoever has not proved it yet keeps nobody else away.
CREATE UNIQUE INDEX alias_once ON aliases.alias (kind, search) WHERE state IN ('active', 'paused');
CREATE INDEX alias_found ON aliases.alias (search);
CREATE INDEX alias_client ON aliases.alias (client_id);
CREATE INDEX alias_shown ON aliases.alias (shown text_pattern_ops) WHERE sealed IS NULL;
GRANT SELECT, INSERT, UPDATE (client_id, office_id, state, proved, reason, paused_until, wide, wide_at, deleted_on, version, change_id) ON aliases.alias TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON aliases.alias FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- One account for each currency. The first one is the main one.
CREATE TABLE aliases.target (
    alias_id   uuid NOT NULL REFERENCES aliases.alias,
    currency   text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    account_id uuid NOT NULL,
    place      integer NOT NULL CHECK (place >= 0),
    PRIMARY KEY (alias_id, currency)
);
CREATE INDEX target_account ON aliases.target (account_id);
GRANT SELECT, INSERT, DELETE ON aliases.target TO binas_app;

CREATE TABLE aliases.step (
    id        uuid PRIMARY KEY,
    alias_id  uuid NOT NULL REFERENCES aliases.alias,
    what      text NOT NULL CHECK (what IN ('made', 'proved', 'accounts', 'paused', 'opened', 'deleted', 'wide', 'not_wide', 'listed', 'taken_off', 'not_listed', 'elsewhere')),
    about     text CHECK (length(about) BETWEEN 1 AND 300),
    by_client boolean NOT NULL,
    day       date NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX step_alias ON aliases.step (alias_id, id DESC);
GRANT SELECT, INSERT ON aliases.step TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON aliases.step FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What the national list should know and what it knows. sent is the alias and
-- the account there, so that a change is seen.
CREATE TABLE aliases.listed (
    alias_id    uuid PRIMARY KEY REFERENCES aliases.alias,
    partner_id  uuid NOT NULL,
    state       text NOT NULL CHECK (state IN ('waiting', 'listed', 'problem', 'off')),
    account_id  uuid,               -- what the list has now
    move        boolean NOT NULL DEFAULT false,  -- take it over from another institution
    why         text CHECK (length(why) BETWEEN 1 AND 300),
    tries       integer NOT NULL DEFAULT 0,
    next_at     timestamptz,        -- when it is asked the next time
    told_at     timestamptz,
    compared_at timestamptz
);
CREATE INDEX listed_next ON aliases.listed (next_at) WHERE next_at IS NOT NULL;
CREATE INDEX listed_state ON aliases.listed (state, alias_id);
CREATE INDEX listed_compared ON aliases.listed (compared_at NULLS FIRST) WHERE state = 'listed';
GRANT SELECT, INSERT, UPDATE (partner_id, state, account_id, move, why, tries, next_at, told_at, compared_at) ON aliases.listed TO binas_app;

-- How often somebody searched on a day, and what was found last. A payment
-- names what was found, so the sender never sees an account number.
CREATE TABLE aliases.searches (
    who   uuid NOT NULL,
    day   date NOT NULL,
    times integer NOT NULL,
    PRIMARY KEY (who, day)
);
GRANT SELECT, INSERT, DELETE, UPDATE (times) ON aliases.searches TO binas_app;
CREATE TABLE aliases.found (
    id         uuid PRIMARY KEY,
    who        uuid NOT NULL,
    search     bytea NOT NULL,
    shown      text NOT NULL,
    name       text NOT NULL,
    alias_id   uuid,
    extra_id   uuid,
    account_id uuid,
    bank_id    uuid,
    number     bytea,    -- at the other bank, sealed
    ends_at    timestamptz NOT NULL,
    CHECK ((account_id IS NULL) = (bank_id IS NOT NULL)),
    CHECK ((bank_id IS NULL) = (number IS NULL))
);
CREATE INDEX found_end ON aliases.found (ends_at);
GRANT SELECT, INSERT, DELETE ON aliases.found TO binas_app;

-- Numbers that pay into a real account, to know who paid.
CREATE TABLE aliases.extra (
    id         uuid PRIMARY KEY,
    number     text NOT NULL CONSTRAINT extra_number UNIQUE,
    account_id uuid NOT NULL,
    office_id  uuid NOT NULL,
    payer      text NOT NULL CHECK (length(payer) BETWEEN 1 AND 40),
    name       text CHECK (length(name) BETWEEN 1 AND 100),
    active     boolean NOT NULL,
    version    integer NOT NULL CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX extra_payer ON aliases.extra (account_id, lower(payer));
GRANT SELECT, INSERT, UPDATE (office_id, name, active, version, change_id) ON aliases.extra TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON aliases.extra FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TABLE aliases.paid (
    entry_id      uuid PRIMARY KEY,
    extra_id      uuid NOT NULL REFERENCES aliases.extra,
    amount        platform.amount NOT NULL,
    business_date date NOT NULL
);
CREATE INDEX paid_extra ON aliases.paid (extra_id, entry_id DESC);
GRANT SELECT, INSERT, DELETE ON aliases.paid TO binas_app;

-- Names that only the client sees, sealed, for own accounts and for people who
-- get money again. about is sealed too: who they are.
CREATE TABLE aliases.own_name (
    client_id  uuid NOT NULL,
    account_id uuid NOT NULL,
    name       bytea NOT NULL,
    PRIMARY KEY (client_id, account_id)
);
GRANT SELECT, INSERT, DELETE, UPDATE (name) ON aliases.own_name TO binas_app;
CREATE TABLE aliases.receiver (
    id        uuid PRIMARY KEY,
    client_id uuid NOT NULL,
    name      bytea NOT NULL,
    about     bytea NOT NULL,
    same      bytea NOT NULL,
    UNIQUE (client_id, same)
);
GRANT SELECT, INSERT, DELETE, UPDATE (name) ON aliases.receiver TO binas_app;
