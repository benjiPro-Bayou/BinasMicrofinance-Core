-- Piece 3A, sixth part: bills of power, water, schools and others.

-- A bill is a payment too. It goes to the biller itself and to no bank.
ALTER TABLE payments.payment DROP CONSTRAINT payment_arrival;
ALTER TABLE payments.payment
    ADD COLUMN bill_key       text CHECK (length(bill_key) BETWEEN 1 AND 120),
    ADD COLUMN bill_reference text CHECK (length(bill_reference) BETWEEN 1 AND 100),
    ADD COLUMN bill_period    text CHECK (length(bill_period) BETWEEN 1 AND 100),
    ADD COLUMN bill_due       date,
    ADD COLUMN late_charge    platform.amount NOT NULL DEFAULT 0 CHECK (late_charge >= 0),
    ADD COLUMN number_found   bytea,                        -- to warn when the same is paid again
    ADD COLUMN token          bytea,                        -- sealed: the code for prepaid power
    ADD CONSTRAINT payment_arrival CHECK ((service = 'reverse') = (arrival_id IS NOT NULL) AND (service IN ('reverse', 'bill')) = (bank_id IS NULL)),
    ADD CONSTRAINT payment_bill CHECK (service = 'bill' OR num_nonnulls(bill_key, bill_reference, bill_period, bill_due, number_found, token) = 0 AND late_charge = 0);
CREATE INDEX payment_bill_again ON payments.payment (number_found, id) WHERE number_found IS NOT NULL;
GRANT UPDATE (token) ON payments.payment TO binas_app;

-- What a biller said about a bill. The payer sees it before the yes.
CREATE TABLE payments.bill_check (
    id           uuid PRIMARY KEY,
    partner_id   uuid NOT NULL,
    number_found bytea NOT NULL,
    key          text NOT NULL CHECK (length(key) BETWEEN 1 AND 120), -- under which it is paid once
    reference    text CHECK (length(reference) BETWEEN 1 AND 100),
    name         text CHECK (length(name) BETWEEN 1 AND 200),
    amount       platform.amount NOT NULL CHECK (amount > 0),
    due_on       date,
    period       text CHECK (length(period) BETWEEN 1 AND 100)
) PARTITION BY RANGE (id);
INSERT INTO platform.split_table VALUES ('payments.bill_check', 'week', 30, 7);
GRANT SELECT, INSERT ON payments.bill_check TO binas_app;

-- What was paid of each bill. Two who pay the same bill at the same moment
-- come one after the other here.
CREATE TABLE payments.bill_paid (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    key        text NOT NULL,
    owed       platform.amount NOT NULL CHECK (owed > 0),   -- when the first part of it was paid
    taken      platform.amount NOT NULL CHECK (taken >= 0),
    PRIMARY KEY (partner_id, key)
);
GRANT SELECT, INSERT, UPDATE (owed, taken) ON payments.bill_paid TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.bill_paid FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- The bills that a biller sends in a file. Each file has all open bills, so
-- only those of the last day on which one came can be paid.
CREATE TABLE payments.bill (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    partner_id   uuid NOT NULL REFERENCES partners.partner,
    reference    text NOT NULL CHECK (length(reference) BETWEEN 1 AND 100),
    number_found bytea NOT NULL,
    name         text CHECK (length(name) BETWEEN 1 AND 200),
    amount       platform.amount NOT NULL CHECK (amount > 0),
    due_on       date,
    period       text CHECK (length(period) BETWEEN 1 AND 100),
    listed_on    date NOT NULL,
    change_id    uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX bill_once ON payments.bill (partner_id, reference);
CREATE INDEX bill_number ON payments.bill (partner_id, number_found);
CREATE INDEX bill_listed ON payments.bill (partner_id, listed_on);
GRANT SELECT, INSERT, UPDATE (number_found, name, amount, due_on, period, listed_on, change_id) ON payments.bill TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.bill FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What the biller leaves to us, when we keep it at the settlement. Below zero
-- when more bills came back than were paid.
ALTER TABLE payments.settlement DROP CONSTRAINT settlement_check, ADD COLUMN commission platform.amount NOT NULL DEFAULT 0;
ALTER TABLE payments.settlement ADD CONSTRAINT settlement_net CHECK (net = paid - given_back - came + sent_back - commission);

SELECT platform.add_parts(120);
