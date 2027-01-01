-- Piece 3A, fifth part: settlement with partners, and their reports compared
-- with ours.

-- One transfer at the bank that settles what is open with a partner.
CREATE TABLE payments.settlement (
    id            uuid PRIMARY KEY,
    partner_id    uuid NOT NULL REFERENCES partners.partner,
    currency      text NOT NULL,
    until         timestamptz NOT NULL,                    -- what ended up to this moment is in it
    paid          platform.amount NOT NULL CHECK (paid >= 0),       -- of clients to others, with what the partner takes
    given_back    platform.amount NOT NULL CHECK (given_back >= 0), -- of that
    came          platform.amount NOT NULL CHECK (came >= 0),       -- for our clients
    sent_back     platform.amount NOT NULL CHECK (sent_back >= 0),  -- of that
    pieces        integer NOT NULL CHECK (pieces > 0),
    net           platform.amount NOT NULL,                -- above zero: we pay
    moved         platform.amount NOT NULL,                -- at the bank, the same way round
    reference     text NOT NULL CHECK (length(reference) BETWEEN 1 AND 60),
    note          text CHECK (length(note) BETWEEN 1 AND 300),
    entry_id      uuid NOT NULL,
    user_id       uuid NOT NULL,
    business_date date NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK (net = paid - given_back - came + sent_back),
    CHECK (net * moved >= 0)
);
CREATE UNIQUE INDEX settlement_reference ON payments.settlement (partner_id, lower(reference));
CREATE INDEX settlement_partner ON payments.settlement (partner_id, id);
GRANT SELECT, INSERT ON payments.settlement TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON payments.settlement FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- One line of the report of a partner.
CREATE TABLE payments.report_line (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    partner_id    uuid NOT NULL REFERENCES partners.partner,
    side          text NOT NULL CHECK (side IN ('out', 'in')), -- as we see it: out is money that the partner got for others
    reference     text NOT NULL CHECK (length(reference) BETWEEN 1 AND 100),
    day           date NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount > 0),
    about         text CHECK (length(about) BETWEEN 1 AND 300),
    compared      boolean NOT NULL DEFAULT false,          -- it is like ours, or somebody knows why not
    change_id     uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX report_line_once ON payments.report_line (partner_id, side, reference);
CREATE INDEX report_line_day ON payments.report_line (partner_id, day);
CREATE INDEX report_line_left ON payments.report_line (partner_id, day) WHERE NOT compared;
GRANT SELECT, INSERT, UPDATE (compared) ON payments.report_line TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.report_line FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

ALTER TABLE payments.payment
    ADD COLUMN ended_at      timestamptz,
    ADD COLUMN settlement_id uuid,
    ADD COLUMN compared      boolean NOT NULL DEFAULT false;
ALTER TABLE payments.arrival
    ADD COLUMN settlement_id uuid,
    ADD COLUMN compared      boolean NOT NULL DEFAULT false;
ALTER TABLE payments.given_back
    ADD COLUMN settlement_id uuid,
    ADD COLUMN compared      boolean NOT NULL DEFAULT false;
GRANT UPDATE (ended_at, settlement_id, compared) ON payments.payment TO binas_app;
GRANT UPDATE (settlement_id, compared) ON payments.arrival, payments.given_back TO binas_app;
CREATE INDEX payment_settlement ON payments.payment (settlement_id, id) WHERE settlement_id IS NOT NULL;
CREATE INDEX arrival_settlement ON payments.arrival (settlement_id, id) WHERE settlement_id IS NOT NULL;
CREATE INDEX payment_to_compare ON payments.payment (partner_id, business_date) WHERE state = 'paid' AND NOT compared;
CREATE INDEX arrival_to_compare ON payments.arrival (partner_id, business_date) WHERE NOT compared;
CREATE INDEX given_back_to_compare ON payments.given_back (partner_id, business_date) WHERE NOT compared;

-- Ours, as a partner would report it.
CREATE VIEW payments.ours WITH (security_invoker = true) AS
    SELECT id, 'payment' AS kind, partner_id, 'out' AS side, reference, partner_reference AS other, arrives AS amount, business_date AS day, id AS about
    FROM payments.payment WHERE state = 'paid' AND NOT compared
    UNION ALL
    SELECT id, 'arrival', partner_id, 'in', reference, partner_reference, amount, business_date, id FROM payments.arrival WHERE NOT compared
    UNION ALL
    SELECT id, 'given_back', partner_id, 'in', reference, NULL, amount, business_date, payment_id FROM payments.given_back WHERE NOT compared;
GRANT SELECT ON payments.ours TO binas_app;

-- What somebody found out about a difference.
CREATE TABLE payments.solved (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    partner_id uuid NOT NULL REFERENCES partners.partner,
    kind       text NOT NULL CHECK (kind IN ('missing', 'extra', 'different')),
    ours_id    uuid,
    line_id    uuid REFERENCES payments.report_line,
    note       text NOT NULL CHECK (length(note) BETWEEN 1 AND 300),
    user_id    uuid NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((kind <> 'extra') = (ours_id IS NOT NULL) AND (kind <> 'missing') = (line_id IS NOT NULL))
);
CREATE INDEX solved_partner ON payments.solved (partner_id, id);
GRANT SELECT, INSERT ON payments.solved TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON payments.solved FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
