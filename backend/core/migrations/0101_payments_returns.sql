-- Piece 3A, fourth part: money that is given back, and disputes.

-- Money that came in and goes back is a payment too, with the same answers of
-- the partner. It has no bank of our list, only the one that the sender named.
ALTER TABLE payments.payment
    ADD COLUMN arrival_id uuid,
    ADD COLUMN other_bank text CHECK (length(other_bank) <= 100),
    ADD COLUMN returned   platform.amount NOT NULL DEFAULT 0,
    ALTER COLUMN bank_id DROP NOT NULL,
    ADD CONSTRAINT payment_returned CHECK (returned BETWEEN 0 AND arrives AND (returned = 0 OR state = 'paid')),
    ADD CONSTRAINT payment_arrival CHECK ((service = 'reverse') = (arrival_id IS NOT NULL) AND (service = 'reverse') = (bank_id IS NULL));
CREATE INDEX payment_arrival_id ON payments.payment (arrival_id) WHERE arrival_id IS NOT NULL;
GRANT UPDATE (returned) ON payments.payment TO binas_app;

-- What went back or is on its way back is never more than what came.
ALTER TABLE payments.arrival
    ADD COLUMN returned platform.amount NOT NULL DEFAULT 0,
    ADD CONSTRAINT arrival_returned CHECK (returned BETWEEN 0 AND amount);
GRANT UPDATE (returned) ON payments.arrival TO binas_app;

ALTER TABLE payments.step DROP CONSTRAINT step_what_check, ADD CONSTRAINT step_what_check
    CHECK (what IN ('booked', 'sent', 'no_answer', 'not_sent', 'asked', 'other_partner', 'paid', 'failed', 'decided', 'returned'));

-- Money that a partner gave back after a payment was paid there.
CREATE TABLE payments.given_back (
    id            uuid PRIMARY KEY,
    payment_id    uuid NOT NULL,
    partner_id    uuid NOT NULL REFERENCES partners.partner,
    reference     text NOT NULL CHECK (length(reference) BETWEEN 1 AND 60), -- of the partner
    amount        platform.amount NOT NULL CHECK (amount > 0),
    reason        text NOT NULL CHECK (length(reason) BETWEEN 1 AND 300),
    entry_id      uuid NOT NULL,
    user_id       uuid,                           -- who wrote it down; none when the partner said it
    settled       boolean NOT NULL DEFAULT false,
    business_date date NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX given_back_once ON payments.given_back (partner_id, reference);
CREATE INDEX given_back_payment ON payments.given_back (payment_id);
CREATE INDEX given_back_left ON payments.given_back (partner_id) WHERE NOT settled;
GRANT SELECT, INSERT, UPDATE (settled) ON payments.given_back TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.given_back FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- A question between us and a partner about one payment, with a last day.
CREATE TABLE payments.dispute (
    id                uuid PRIMARY KEY,
    version           integer NOT NULL CHECK (version > 0),
    payment_id        uuid,
    arrival_id        uuid,
    partner_id        uuid NOT NULL REFERENCES partners.partner,
    office_id         uuid NOT NULL REFERENCES organisation.office, -- of the account
    raised_by         text NOT NULL CHECK (raised_by IN ('us', 'partner')),
    reason            text NOT NULL CHECK (reason IN ('wrong_account', 'twice', 'not_received', 'not_allowed', 'other')),
    amount            platform.amount NOT NULL CHECK (amount > 0),
    about             text NOT NULL CHECK (length(about) BETWEEN 1 AND 300),
    partner_reference text CHECK (length(partner_reference) BETWEEN 1 AND 60),
    opened_on         date NOT NULL,
    last_date         date NOT NULL,
    owner_id          uuid NOT NULL REFERENCES organisation.employee,
    outcome           text CHECK (outcome IN ('given_back', 'partly', 'refused', 'withdrawn')), -- none while it is open
    outcome_note      text CHECK (length(outcome_note) BETWEEN 1 AND 300),
    closed_on         date,
    change_id         uuid NOT NULL REFERENCES platform.change,
    CHECK (num_nonnulls(payment_id, arrival_id) = 1),
    CHECK (last_date >= opened_on),
    CHECK (num_nonnulls(outcome, outcome_note, closed_on) IN (0, 3))
);
CREATE UNIQUE INDEX dispute_open ON payments.dispute (coalesce(payment_id, arrival_id)) WHERE outcome IS NULL;
CREATE INDEX dispute_last ON payments.dispute (last_date, id) WHERE outcome IS NULL;
CREATE INDEX dispute_about ON payments.dispute (coalesce(payment_id, arrival_id), id);
GRANT SELECT, INSERT, UPDATE (version, partner_reference, last_date, owner_id, outcome, outcome_note, closed_on, change_id) ON payments.dispute TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.dispute FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
