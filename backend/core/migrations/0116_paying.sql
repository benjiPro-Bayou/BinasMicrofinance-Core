-- Piece 3G: payments that clients make themselves. First comes a question:
-- what it costs and who gets it. The yes names only that question and its
-- total, so nothing can change in between, and the same yes twice pays once.

CREATE SCHEMA paying;
GRANT USAGE ON SCHEMA paying TO binas_app;

CREATE TABLE paying.question (
    id         uuid PRIMARY KEY,
    client_id  uuid NOT NULL,
    account_id uuid NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('own', 'person', 'bank', 'bill', 'loan')),
    total      platform.amount,     -- nothing when it cannot be paid
    sealed     bytea NOT NULL,      -- who gets it and what was asked, closed
    ends_at    timestamptz NOT NULL
);
CREATE INDEX question_end ON paying.question (ends_at);
GRANT SELECT, INSERT, DELETE ON paying.question TO binas_app;

-- What was paid. Whether it arrived stands with the partner payment; here is
-- what the client saw and signed.
CREATE TABLE paying.payment (
    id            uuid PRIMARY KEY,  -- of the question
    client_id     uuid NOT NULL,
    account_id    uuid NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('own', 'person', 'bank', 'bill', 'loan')),
    channel       text NOT NULL,
    number        text NOT NULL,
    partner_payment_id uuid CONSTRAINT payment_partner UNIQUE,
    entry_id      uuid,              -- of a payment that stayed here
    currency      text NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount > 0),
    total         platform.amount NOT NULL CHECK (total > 0),
    sealed        bytea NOT NULL,
    phone         text NOT NULL,     -- which signed it
    nonce         text NOT NULL,
    signature     bytea NOT NULL,
    business_date date NOT NULL,
    made_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((partner_payment_id IS NULL) = (entry_id IS NOT NULL))
);
CREATE INDEX payment_client ON paying.payment (client_id, business_date DESC, id DESC);
GRANT SELECT, INSERT, UPDATE (client_id) ON paying.payment TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON paying.payment FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
