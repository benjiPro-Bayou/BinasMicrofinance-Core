-- Piece 3A, third part: money that comes from another bank or wallet to an
-- account of a client.

CREATE TABLE payments.arrival (
    id                uuid PRIMARY KEY,
    reference         text NOT NULL CHECK (reference ~ '^[0-9]{12}$'),
    partner_id        uuid NOT NULL REFERENCES partners.partner,
    settings_number   integer NOT NULL,
    partner_reference text NOT NULL CHECK (length(partner_reference) BETWEEN 1 AND 60),
    home_id           uuid NOT NULL REFERENCES organisation.office, -- of the account
    account_id        uuid NOT NULL,
    client_id         uuid NOT NULL,
    currency          text NOT NULL,
    amount            platform.amount NOT NULL CHECK (amount > 0),
    from_name         text NOT NULL CHECK (length(from_name) BETWEEN 1 AND 200),
    from_bank         text CHECK (length(from_bank) <= 100),
    from_number       bytea,                                -- sealed
    from_end          text CHECK (length(from_end) <= 4),
    note              text CHECK (length(note) <= 140),
    entry_id          uuid NOT NULL,
    settled           boolean NOT NULL DEFAULT false,       -- nothing of it is left on the clearing account
    business_date     date NOT NULL,
    change_id         uuid NOT NULL REFERENCES platform.change
) PARTITION BY RANGE (id);
CREATE INDEX arrival_left ON payments.arrival (partner_id) WHERE NOT settled;
CREATE INDEX arrival_reference ON payments.arrival (reference);
CREATE INDEX arrival_partner_reference ON payments.arrival (partner_reference);
CREATE INDEX arrival_partner ON payments.arrival (partner_id, id);
CREATE INDEX arrival_account ON payments.arrival (account_id, id);
CREATE INDEX arrival_client ON payments.arrival (client_id, id);
CREATE INDEX arrival_entry ON payments.arrival (entry_id);
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('payments.arrival', 'month', NULL, 3653);
GRANT SELECT, INSERT, UPDATE (settled) ON payments.arrival TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON payments.arrival FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Each reference of a partner brings money once. The print belongs to what was
-- asked, so the same number for something else is refused.
CREATE TABLE payments.arrival_key (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    reference  text NOT NULL,
    print      bytea NOT NULL,
    arrival_id uuid NOT NULL,
    PRIMARY KEY (partner_id, reference)
);
GRANT SELECT, INSERT ON payments.arrival_key TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON payments.arrival_key FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

SELECT platform.add_parts(120);
