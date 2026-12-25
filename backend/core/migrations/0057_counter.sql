-- Piece 2F: clients at the counter. A payment here changes the drawer, the
-- account and the ledger together. The database keeps:
--   * a receipt has a number that no other receipt has;
--   * whoever pays out without a second person has written a payment for the
--     daily list, and the list is complete;
--   * a payment is taken back once, and a cheque ends once.

CREATE SCHEMA counter;
GRANT USAGE ON SCHEMA counter TO binas_app;

-- Up to which amounts the counter works on its own: for one office with all
-- below it, or for everybody. The nearest office counts.
CREATE TABLE counter.rule (
    id        uuid PRIMARY KEY,
    office_id uuid REFERENCES organisation.office, -- nothing: for all
    alone     platform.amount NOT NULL CHECK (alone >= 0),
    elsewhere platform.amount NOT NULL CHECK (elsewhere >= 0),
    reason    text NOT NULL CHECK (length(reason) <= 300),
    ended     boolean NOT NULL DEFAULT false,
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX rule_office ON counter.rule (office_id) NULLS NOT DISTINCT WHERE NOT ended;
GRANT SELECT, INSERT, UPDATE (alone, elsewhere, reason, ended, version, change_id) ON counter.rule TO binas_app;

-- Every payment at a counter. Its key is the one of the entry in the ledger.
CREATE TABLE counter.payment (
    id            uuid PRIMARY KEY,
    kind          text NOT NULL CHECK (kind IN ('deposit', 'withdrawal', 'transfer')),
    office_id     uuid NOT NULL REFERENCES organisation.office, -- where the client stood
    turn_id       uuid,                                         -- the drawer
    user_id       uuid NOT NULL,
    account_id    uuid NOT NULL,
    client_id     uuid NOT NULL,
    to_id         uuid,
    currency      text NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount <> 0), -- below zero takes back another one
    charges       platform.amount NOT NULL,
    balance       platform.amount NOT NULL,                     -- on the account after it
    cash          boolean NOT NULL,
    receipt       text NOT NULL,
    person        text,
    note          text,
    unchecked     boolean NOT NULL,
    elsewhere     boolean NOT NULL,                             -- the client belongs to another branch
    undoes        uuid,
    request_id    uuid,                                         -- the request that a second person approved
    business_date date NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((kind = 'transfer') = (to_id IS NOT NULL)),
    CHECK ((undoes IS NULL) = (amount > 0)),
    CHECK (NOT unchecked OR kind = 'withdrawal' AND cash AND undoes IS NULL)
) PARTITION BY RANGE (id);
CREATE INDEX payment_office ON counter.payment (office_id, id);
CREATE INDEX payment_user ON counter.payment (user_id, id);
CREATE INDEX payment_receipt ON counter.payment (receipt);
CREATE INDEX payment_account ON counter.payment (account_id, id);
CREATE INDEX payment_change ON counter.payment (change_id);
CREATE INDEX payment_request ON counter.payment (request_id) WHERE request_id IS NOT NULL;
CREATE INDEX payment_day ON counter.payment USING brin (business_date);
CREATE INDEX payment_unchecked ON counter.payment (office_id, business_date, id) WHERE unchecked;
CREATE INDEX payment_client ON counter.payment (client_id, business_date) WHERE unchecked OR elsewhere;
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('counter.payment', 'month', NULL, 3653);
GRANT SELECT, INSERT ON counter.payment TO binas_app;

CREATE TABLE counter.undone (
    payment_id uuid PRIMARY KEY,
    by_id      uuid NOT NULL UNIQUE,
    change_id  uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON counter.undone TO binas_app;

-- Somebody read the list of payments that nobody checked. A payment after it
-- makes the list unread again.
CREATE TABLE counter.reading (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    office_id     uuid NOT NULL REFERENCES organisation.office,
    business_date date NOT NULL,
    payments      integer NOT NULL CHECK (payments > 0),
    total         platform.amount NOT NULL,
    user_id       uuid NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX reading_day ON counter.reading (office_id, business_date, id);
GRANT SELECT, INSERT (office_id, business_date, payments, total, user_id, change_id) ON counter.reading TO binas_app;

-- Who read a list did not pay out what is on it.
CREATE FUNCTION counter.other_reader() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF EXISTS (SELECT FROM counter.payment WHERE office_id = NEW.office_id AND business_date = NEW.business_date AND unchecked AND user_id = NEW.user_id) THEN
        RAISE EXCEPTION 'somebody else reads the list' USING ERRCODE = 'check_violation', CONSTRAINT = 'reading_own';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER other_reader BEFORE INSERT ON counter.reading FOR EACH ROW EXECUTE FUNCTION counter.other_reader();

-- Cheques that clients paid in. The money is on the account, but held until
-- the other bank has paid.
CREATE TABLE counter.cheque (
    payment_id      uuid PRIMARY KEY,
    office_id       uuid NOT NULL REFERENCES organisation.office,
    account_id      uuid NOT NULL,
    client_id       uuid NOT NULL,
    payment_type_id uuid NOT NULL,
    number          text NOT NULL,
    bank            text NOT NULL,
    currency        text NOT NULL,
    amount          platform.amount NOT NULL CHECK (amount > 0),
    receipt         text NOT NULL,
    business_date   date NOT NULL,
    state           text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'paid', 'returned')),
    ended_on        date,
    reason          text,
    charge_id       uuid,
    version         integer NOT NULL DEFAULT 1,
    change_id       uuid NOT NULL REFERENCES platform.change,
    end_id          uuid REFERENCES platform.change,
    CHECK ((state = 'waiting') = (ended_on IS NULL)),
    CHECK ((ended_on IS NULL) = (end_id IS NULL)),
    CHECK (state <> 'returned' OR reason IS NOT NULL)
);
CREATE UNIQUE INDEX cheque_once ON counter.cheque (lower(bank), number) WHERE state <> 'returned';
CREATE INDEX cheque_office ON counter.cheque (office_id, payment_id);
CREATE INDEX cheque_open ON counter.cheque (office_id, payment_id) WHERE state = 'waiting';
CREATE INDEX cheque_account ON counter.cheque (account_id);
GRANT SELECT, INSERT (payment_id, office_id, account_id, client_id, payment_type_id, number, bank, currency, amount, receipt, business_date, change_id),
    UPDATE (state, ended_on, reason, charge_id, version, end_id) ON counter.cheque TO binas_app;
CREATE TRIGGER ended_stays BEFORE UPDATE ON counter.cheque FOR EACH ROW WHEN (OLD.state <> 'waiting') EXECUTE FUNCTION platform.refuse_rewrite();

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['rule', 'cheque'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_delete BEFORE DELETE ON counter.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['payment', 'undone', 'reading'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON counter.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;

-- A change that says that it was small enough for one person is on the list.
CREATE FUNCTION counter.small_is_listed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM counter.payment WHERE change_id = NEW.id AND unchecked) THEN
        RAISE EXCEPTION 'change % (%) is not on the list of payments without a checker', NEW.id, NEW.action USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER small_is_listed AFTER INSERT ON platform.change DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.no_approval_reason = 'small_amount') EXECUTE FUNCTION counter.small_is_listed();

-- What reports read. A payment that was taken back stays, with its opposite.
CREATE VIEW report.counter_payments WITH (security_barrier) AS
SELECT p.id AS payment_id, p.kind, p.office_id, p.turn_id, p.user_id, p.account_id, p.client_id, p.to_id, p.currency, p.amount::numeric AS amount, p.charges::numeric AS charges, p.cash, p.receipt, p.note,
    p.unchecked, p.elsewhere, p.undoes, u.by_id AS undone_by, p.business_date, uuid_extract_timestamp(p.id) AS paid_at
FROM counter.payment p LEFT JOIN counter.undone u ON u.payment_id = p.id
WHERE (SELECT report.everywhere()) OR p.office_id IN (SELECT report.offices());

CREATE VIEW report.counter_readings WITH (security_barrier) AS
SELECT DISTINCT ON (r.office_id, r.business_date) r.office_id, r.business_date, r.payments, r.total::numeric AS total, r.user_id, uuid_extract_timestamp(r.id) AS read_at
FROM counter.reading r WHERE (SELECT report.everywhere()) OR r.office_id IN (SELECT report.offices())
ORDER BY r.office_id, r.business_date, r.id DESC;

CREATE VIEW report.counter_cheques WITH (security_barrier) AS
SELECT c.payment_id, c.office_id, c.account_id, c.client_id, c.number, c.bank, c.currency, c.amount::numeric AS amount, c.receipt, c.business_date, c.state, c.ended_on, c.reason
FROM counter.cheque c WHERE (SELECT report.everywhere()) OR c.office_id IN (SELECT report.offices());

GRANT SELECT ON report.counter_payments, report.counter_readings, report.counter_cheques TO binas_report;

SELECT platform.add_parts(120);
