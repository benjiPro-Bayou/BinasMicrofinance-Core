-- Piece 3A, second part: payments of clients to other banks and wallets.

CREATE SCHEMA payments;
GRANT USAGE ON SCHEMA payments TO binas_app;

-- What a partner said about a number. A client sees the name before the yes.
CREATE TABLE payments.name_check (
    id           uuid PRIMARY KEY,
    partner_id   uuid NOT NULL,
    bank_id      uuid NOT NULL,
    number_found bytea NOT NULL,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 200)
) PARTITION BY RANGE (id);
INSERT INTO platform.split_table VALUES ('payments.name_check', 'week', 30, 7);
GRANT SELECT, INSERT ON payments.name_check TO binas_app;

-- The number that both sides know: the last digit of the year, the day of the
-- year, and eight digits. Card switches take no more than twelve.
CREATE SEQUENCE payments.reference MAXVALUE 99999999 CYCLE;
GRANT USAGE ON SEQUENCE payments.reference TO binas_app;

-- One payment of a client to another bank or wallet. The money leaves the
-- account with the first entry and lies on the clearing account until the
-- partner says what happened.
CREATE TABLE payments.payment (
    id                uuid PRIMARY KEY,
    version           integer NOT NULL DEFAULT 1,
    reference         text NOT NULL CHECK (reference ~ '^[0-9]{12}$'),
    state             text NOT NULL CHECK (state IN ('approved', 'sending', 'unknown', 'paid', 'failed')),
    partner_id        uuid NOT NULL REFERENCES partners.partner,
    settings_number   integer NOT NULL,
    first_partner_id  uuid REFERENCES partners.partner,      -- who surely did not get it
    service           text NOT NULL,
    bank_id           uuid NOT NULL REFERENCES partners.bank,
    channel           text NOT NULL,
    office_id         uuid NOT NULL REFERENCES organisation.office, -- where the client asked
    home_id           uuid NOT NULL REFERENCES organisation.office, -- of the account
    user_id           uuid,
    account_id        uuid NOT NULL,
    client_id         uuid NOT NULL,
    currency          text NOT NULL,
    amount            platform.amount NOT NULL CHECK (amount > 0), -- as the client wrote it
    arrives           platform.amount NOT NULL CHECK (arrives > 0),
    fee               platform.amount NOT NULL CHECK (fee >= 0),
    tax               platform.amount NOT NULL CHECK (tax >= 0),
    partner_fee       platform.amount NOT NULL CHECK (partner_fee >= 0),
    number            bytea NOT NULL,                       -- sealed
    number_end        text NOT NULL CHECK (length(number_end) <= 4),
    name              text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    note              text CHECK (length(note) <= 140),
    partner_reference text CHECK (length(partner_reference) <= 100),
    why               text CHECK (length(why) <= 300),
    message_id        uuid,                                 -- the one message that moves the money
    asked             integer NOT NULL DEFAULT 0,           -- questions after it
    next_at           timestamptz,                          -- when the worker looks again
    entry_id          uuid NOT NULL,
    moved_entry       uuid,                                 -- to the clearing account of the second partner
    settled           boolean NOT NULL DEFAULT false,       -- nothing of it is left on the clearing account
    business_date     date NOT NULL,
    request_id        uuid,
    change_id         uuid NOT NULL REFERENCES platform.change,
    CHECK ((state IN ('sending', 'unknown')) <= (message_id IS NOT NULL)),
    CHECK (state <> 'failed' OR settled)
) PARTITION BY RANGE (id);
CREATE INDEX payment_work ON payments.payment (next_at) WHERE state IN ('approved', 'sending', 'unknown');
CREATE INDEX payment_left ON payments.payment (partner_id) WHERE NOT settled;
CREATE INDEX payment_reference ON payments.payment (reference);
CREATE INDEX payment_partner_reference ON payments.payment (partner_reference) WHERE partner_reference IS NOT NULL;
CREATE INDEX payment_partner ON payments.payment (partner_id, id);
CREATE INDEX payment_account ON payments.payment (account_id, id);
CREATE INDEX payment_client ON payments.payment (client_id, business_date);
CREATE INDEX payment_entry ON payments.payment (entry_id);
CREATE INDEX payment_request ON payments.payment (request_id) WHERE request_id IS NOT NULL;
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('payments.payment', 'month', NULL, 3653);
GRANT SELECT, INSERT, UPDATE (version, state, partner_id, settings_number, first_partner_id, partner_fee, partner_reference, why, message_id, asked, next_at, moved_entry, settled) ON payments.payment TO binas_app;

-- Once a payment ended, only the settlement touches it.
CREATE FUNCTION payments.ended_stays() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF OLD.state IN ('paid', 'failed') AND (NEW.state <> OLD.state OR NEW.partner_id <> OLD.partner_id OR OLD.settled AND NOT NEW.settled) THEN
        RAISE EXCEPTION 'this payment has ended' USING ERRCODE = '23514', CONSTRAINT = 'payment_ended';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER ended_stays BEFORE UPDATE ON payments.payment FOR EACH ROW EXECUTE FUNCTION payments.ended_stays();
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.payment FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What happened to a payment, for people.
CREATE TABLE payments.step (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    payment_id uuid NOT NULL,
    what       text NOT NULL CHECK (what IN ('booked', 'sent', 'no_answer', 'not_sent', 'asked', 'other_partner', 'paid', 'failed', 'decided')),
    partner_id uuid NOT NULL,
    about      text CHECK (length(about) <= 300)
) PARTITION BY RANGE (id);
CREATE INDEX step_payment ON payments.step (payment_id, id);
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('payments.step', 'month', NULL, 3653);
GRANT SELECT, INSERT ON payments.step TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON payments.step FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- The money between us and a partner. One payment after the other holds the
-- row, so two at the same moment cannot use the same money.
CREATE TABLE payments.pot (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    kind       text NOT NULL CHECK (kind IN ('with_partner', 'with_us', 'open')),
    currency   text NOT NULL,
    balance    platform.amount NOT NULL DEFAULT 0,
    reserved   platform.amount NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    level      text NOT NULL DEFAULT 'good' CHECK (level IN ('good', 'warn', 'load', 'stop')),
    PRIMARY KEY (partner_id, kind, currency)
);
GRANT SELECT, INSERT, UPDATE (balance, reserved, level) ON payments.pot TO binas_app;

-- What went through a partner on one day, for its limit.
CREATE TABLE payments.day (
    partner_id    uuid NOT NULL REFERENCES partners.partner,
    business_date date NOT NULL,
    currency      text NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (partner_id, business_date, currency)
);
GRANT SELECT, INSERT, UPDATE (amount) ON payments.day TO binas_app;

CREATE TABLE payments.load (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    partner_id uuid NOT NULL REFERENCES partners.partner,
    currency   text NOT NULL,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    reference  text NOT NULL CHECK (length(reference) BETWEEN 1 AND 60),
    note       text CHECK (length(note) <= 300),
    entry_id   uuid NOT NULL,
    user_id    uuid NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change
);
-- One transfer at our bank is one load.
CREATE UNIQUE INDEX load_reference ON payments.load (partner_id, lower(reference));
GRANT SELECT, INSERT ON payments.load TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON payments.load FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

SELECT platform.add_parts(120);
