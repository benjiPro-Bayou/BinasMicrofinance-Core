-- Piece 2D: how much clients can take out, and blocks of all clients of an
-- office. Nothing here is ever deleted: a list shows also what is over. A
-- limit counts by its times, so it begins and ends without any work.

CREATE SCHEMA limits;
GRANT USAGE ON SCHEMA limits TO binas_app;

-- What clients pay out from a district or a branch.
CREATE TABLE limits.office_limit (
    id           uuid PRIMARY KEY,
    offices      uuid[] NOT NULL CHECK (cardinality(offices) > 0),
    kind         text NOT NULL CHECK (kind IN ('cash_at', 'clients_of')),
    currency     text NOT NULL,
    each         platform.amount CHECK (each > 0),
    client_day   platform.amount CHECK (client_day > 0),
    office_day   platform.amount CHECK (office_day > 0),
    transfers    boolean NOT NULL,
    channels     text[] CHECK (cardinality(channels) > 0),   -- nothing for all
    hours        text NOT NULL CHECK (hours IN ('all', 'outside')),
    temporary    boolean NOT NULL,
    reason       text NOT NULL,
    note         text,
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz,
    review_on    date,
    reminded     boolean NOT NULL DEFAULT false,
    end_reason   text,
    replaces_id  uuid REFERENCES limits.office_limit,
    version      integer NOT NULL CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    end_id       uuid REFERENCES platform.change,            -- the change that ended it before its time
    CHECK (num_nonnulls(each, client_day, office_day) > 0),
    CHECK (NOT (kind = 'cash_at' AND transfers)),
    CHECK (temporary OR review_on IS NOT NULL),
    CHECK (NOT temporary OR ends_at IS NOT NULL)
);
CREATE INDEX office_limit_offices ON limits.office_limit USING gin (offices);
CREATE INDEX office_limit_open ON limits.office_limit (ends_at);
CREATE INDEX office_limit_review ON limits.office_limit (review_on) WHERE NOT temporary AND NOT reminded;
GRANT SELECT, INSERT, UPDATE (ends_at, end_reason, end_id, reminded, version) ON limits.office_limit TO binas_app;

-- The most cash that the National Bank lets a client take out, in all
-- branches together. The newest one that began counts.
CREATE TABLE limits.national (
    id            uuid PRIMARY KEY,
    currency      text NOT NULL,
    person_day    platform.amount NOT NULL CHECK (person_day > 0),
    person_month  platform.amount NOT NULL CHECK (person_month >= person_day),
    company_day   platform.amount NOT NULL CHECK (company_day > 0),
    company_month platform.amount NOT NULL CHECK (company_month >= company_day),
    directive     text NOT NULL,
    starts_on     date NOT NULL UNIQUE,
    files         uuid[] NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON limits.national TO binas_app;

-- A client with a permit of the National Bank.
CREATE TABLE limits.special (
    id            uuid PRIMARY KEY,
    client_id     uuid NOT NULL,
    office_id     uuid NOT NULL,                             -- the branch of the client
    reason        text NOT NULL,
    permit_number text NOT NULL,
    permit_on     date NOT NULL,
    last_on       date NOT NULL CHECK (last_on >= permit_on),
    currency      text NOT NULL,
    day           platform.amount NOT NULL CHECK (day > 0),
    month         platform.amount NOT NULL CHECK (month >= day),
    channels      text[] CHECK (cardinality(channels) > 0),
    files         uuid[] NOT NULL CHECK (cardinality(files) > 0),
    note          text,
    starts_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    stopped_at    timestamptz,
    stop_reason   text,
    reminded      boolean NOT NULL DEFAULT false,
    version       integer NOT NULL CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change,
    stop_id       uuid REFERENCES platform.change
);
CREATE INDEX special_client ON limits.special (client_id);
CREATE INDEX special_office ON limits.special (office_id, id);
CREATE INDEX special_last ON limits.special (last_on) WHERE stopped_at IS NULL;
GRANT SELECT, INSERT, UPDATE (client_id, office_id, stopped_at, stop_reason, stop_id, reminded, version) ON limits.special TO binas_app;

-- One client, one amount, one day, once.
CREATE TABLE limits.exception (
    id         uuid PRIMARY KEY,
    client_id  uuid NOT NULL,
    office_id  uuid NOT NULL,
    currency   text NOT NULL,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    on_day     date NOT NULL,
    reason     text NOT NULL,
    note       text,
    files      uuid[] NOT NULL,
    used_at    timestamptz,
    entry_id   uuid,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((used_at IS NULL) = (entry_id IS NULL))
);
CREATE INDEX exception_client ON limits.exception (client_id, on_day);
CREATE INDEX exception_office ON limits.exception (office_id, id);
GRANT SELECT, INSERT, UPDATE (client_id, used_at, entry_id) ON limits.exception TO binas_app;

-- All clients of some offices, or a group of them, are stopped for a time.
CREATE TABLE limits.block (
    id              uuid PRIMARY KEY,
    offices         uuid[] NOT NULL CHECK (cardinality(offices) > 0),
    who             text NOT NULL CHECK (who IN ('all', 'product', 'level', 'companies')),
    product_id      uuid,
    client_level    smallint,
    level           text NOT NULL CHECK (level IN ('services', 'money', 'access')),
    reason          text NOT NULL,
    note            text,
    starts_at       timestamptz NOT NULL,
    ends_at         timestamptz NOT NULL,
    -- One person started it. Until a second one confirms it, it ends early.
    urgent          boolean NOT NULL,
    wanted_until    timestamptz,
    pause_penalties boolean NOT NULL,
    texts           jsonb NOT NULL,                          -- by the language; the others get the usual text
    end_reason      text,
    version         integer NOT NULL CHECK (version > 0),
    change_id       uuid NOT NULL REFERENCES platform.change,
    changed_id      uuid REFERENCES platform.change,         -- the last change of the end
    CHECK ((who = 'product') = (product_id IS NOT NULL)),
    CHECK ((who = 'level') = (client_level IS NOT NULL)),
    CHECK (NOT urgent OR wanted_until IS NOT NULL)
);
CREATE INDEX block_offices ON limits.block USING gin (offices);
CREATE INDEX block_open ON limits.block (ends_at);
GRANT SELECT, INSERT, UPDATE (ends_at, urgent, end_reason, version, changed_id) ON limits.block TO binas_app;

-- Clients whom a block leaves alone, such as a hospital.
CREATE TABLE limits.left_out (
    block_id   uuid NOT NULL REFERENCES limits.block,
    client_id  uuid NOT NULL,
    reason     text NOT NULL,
    from_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    until_at   timestamptz,
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX left_out_now ON limits.left_out (block_id, client_id) WHERE until_at IS NULL;
CREATE INDEX left_out_client ON limits.left_out (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, until_at) ON limits.left_out TO binas_app;

-- Which clients heard of a block or a limit already.
CREATE TABLE limits.telling (
    record_id uuid PRIMARY KEY,
    what      text NOT NULL CHECK (what IN ('block', 'limit')),
    starts_at timestamptz NOT NULL,
    after_id  uuid,
    told      integer NOT NULL DEFAULT 0,
    done      boolean NOT NULL DEFAULT false
);
CREATE INDEX telling_open ON limits.telling (starts_at) WHERE NOT done;
GRANT SELECT, INSERT, UPDATE (after_id, told, done) ON limits.telling TO binas_app;

CREATE TABLE limits.rule (
    version   integer PRIMARY KEY CHECK (version > 0),
    content   jsonb NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON limits.rule TO binas_app;

-- Every payment that a limit or a block stopped. The payment itself was
-- undone, so this is written by itself.
CREATE TABLE limits.stopped (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id  uuid NOT NULL,
    account_id uuid,
    home_id    uuid NOT NULL,
    office_id  uuid NOT NULL,
    channel    text NOT NULL,
    cash       boolean NOT NULL,
    currency   text NOT NULL,
    amount     platform.amount NOT NULL,
    possible   platform.amount,
    by_what    text NOT NULL,
    by_id      uuid,
    name       text NOT NULL,
    user_id    uuid
);
CREATE INDEX stopped_by ON limits.stopped (by_id, id) WHERE by_id IS NOT NULL;
CREATE INDEX stopped_home ON limits.stopped (home_id, id);
CREATE INDEX stopped_office ON limits.stopped (office_id, id);
GRANT SELECT, INSERT (client_id, account_id, home_id, office_id, channel, cash, currency, amount, possible, by_what, by_id, name, user_id) ON limits.stopped TO binas_app;

-- Cash above the limit of the National Bank, with the permit that let it out.
CREATE TABLE limits.above (
    entry_id    uuid PRIMARY KEY,
    client_id   uuid NOT NULL,
    special_id  uuid NOT NULL REFERENCES limits.special,
    national_id uuid NOT NULL REFERENCES limits.national,
    day_total   platform.amount NOT NULL,                    -- with this payment
    month_total platform.amount NOT NULL
);
GRANT SELECT, INSERT ON limits.above TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['office_limit', 'special', 'exception', 'block', 'left_out', 'telling'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_delete BEFORE DELETE ON limits.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['national', 'rule', 'stopped', 'above'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON limits.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;

-- For the National Bank, every week. The amounts come from the accounts, so
-- the report equals them.
CREATE VIEW report.limits_above WITH (security_barrier) AS
SELECT o.entry_id, o.client_id, o.home_id, o.office_id, o.currency, o.amount, o.business_date, o.receipt, a.day_total::numeric AS day_total, a.month_total::numeric AS month_total,
    s.permit_number, s.permit_on, s.last_on, n.directive
FROM limits.above a JOIN report.accounts_out o ON o.entry_id = a.entry_id AND o.client_id = a.client_id JOIN limits.special s ON s.id = a.special_id JOIN limits.national n ON n.id = a.national_id;

CREATE VIEW report.limits_stopped WITH (security_barrier) AS
SELECT s.id AS stopped_id, s.client_id, s.home_id, s.office_id, s.channel, s.cash, s.currency, s.amount::numeric AS amount, s.possible::numeric AS possible, s.by_what, s.name, uuid_extract_timestamp(s.id) AS stopped_at
FROM limits.stopped s WHERE (SELECT report.everywhere()) OR s.home_id IN (SELECT report.offices());

GRANT SELECT ON report.limits_above, report.limits_stopped TO binas_report;
