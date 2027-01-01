-- Piece 3A, first part: banks, switches, mobile money companies and billers
-- with which we exchange payments, and everything that is set for them. No
-- payment goes through a partner yet, and no password stands here.

CREATE SCHEMA partners;
GRANT USAGE ON SCHEMA partners TO binas_app;

CREATE TABLE partners.partner (
    id                uuid PRIMARY KEY,
    code              text NOT NULL CHECK (code ~ '^[A-Z0-9]{2,12}$'),
    name              text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    type              text NOT NULL CHECK (type IN ('bank', 'national_switch', 'payment_gateway', 'mobile_money', 'biller', 'card', 'money_transfer', 'government', 'other')),
    country           text NOT NULL REFERENCES organisation.country,
    contact_technical text NOT NULL CHECK (length(contact_technical) BETWEEN 1 AND 200),
    contact_money     text NOT NULL CHECK (length(contact_money) BETWEEN 1 AND 200),
    contract_from     date,
    contract_until    date,
    version           integer NOT NULL CHECK (version > 0),
    change_id         uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT partner_contract CHECK (contract_until >= contract_from)
);
CREATE UNIQUE INDEX partner_code ON partners.partner (code);
CREATE UNIQUE INDEX partner_name ON partners.partner (lower(name));
GRANT SELECT, INSERT, UPDATE (name, type, country, contact_technical, contact_money, contract_from, contract_until, version, change_id) ON partners.partner TO binas_app;

-- Settings are never changed: new ones get the next number and a time from
-- which they count. So a payment can name the settings with which it began.
CREATE TABLE partners.settings (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    number     integer NOT NULL CHECK (number > 0),
    starts_at  timestamptz NOT NULL,
    made_at    timestamptz NOT NULL DEFAULT now(),
    note       text NOT NULL CHECK (length(note) BETWEEN 1 AND 300),
    content    jsonb NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (partner_id, number)
);
GRANT SELECT, INSERT ON partners.settings TO binas_app;

-- Banks and wallets to which clients can pay.
CREATE TABLE partners.bank (
    id           uuid PRIMARY KEY,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    short_name   text NOT NULL CHECK (length(short_name) BETWEEN 1 AND 30),
    kind         text NOT NULL CHECK (kind IN ('bank', 'wallet', 'microfinance')),
    code         text NOT NULL CHECK (code ~ '^[A-Z0-9]{2,20}$'),
    country      text NOT NULL REFERENCES organisation.country,
    number_least integer NOT NULL CHECK (number_least > 0),
    number_most  integer NOT NULL CHECK (number_most BETWEEN number_least AND 40),
    number_signs text NOT NULL CHECK (number_signs IN ('digits', 'letters_and_digits')),
    check_digit  text NOT NULL CHECK (check_digit IN ('none', 'luhn', 'mod97')),
    alias        boolean NOT NULL,
    partner_id   uuid REFERENCES partners.partner,
    active       boolean NOT NULL,
    version      integer NOT NULL CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX bank_code ON partners.bank (code);
CREATE UNIQUE INDEX bank_name ON partners.bank (lower(name));
GRANT SELECT, INSERT, UPDATE (name, short_name, kind, code, country, number_least, number_most, number_signs, check_digit, alias, partner_id, active, version, change_id) ON partners.bank TO binas_app;

-- Which partner is used for what: one list, changed as a whole.
CREATE TABLE partners.choices (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    content   jsonb NOT NULL,
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (content, version, change_id) ON partners.choices TO binas_app;

CREATE TRIGGER refuse_delete BEFORE DELETE ON partners.partner FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON partners.settings FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON partners.bank FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON partners.choices FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
