-- Piece 2I: possible debts. Guarantees, letters of credit and credit lines that
-- nobody used yet stand outside the balance sheet and are shown under it.

CREATE SCHEMA possible;
GRANT USAGE ON SCHEMA possible TO binas_app;

CREATE TABLE possible.debt (
    id          uuid PRIMARY KEY,
    number      bigint GENERATED ALWAYS AS IDENTITY (START 1001) UNIQUE,
    kind        text NOT NULL CHECK (kind IN ('guarantee', 'letter_of_credit', 'credit_line')),
    client_id   uuid NOT NULL,
    office_id   uuid NOT NULL,
    beneficiary text NOT NULL CHECK (length(beneficiary) BETWEEN 1 AND 150),
    currency    text NOT NULL,
    amount      platform.amount NOT NULL CHECK (amount > 0),
    used        platform.amount NOT NULL DEFAULT 0 CHECK (used >= 0 AND used <= amount),
    security    platform.amount NOT NULL CHECK (security >= 0),
    security_is text CHECK (length(security_is) <= 200),
    starts_on   date NOT NULL,
    ends_on     date NOT NULL CHECK (ends_on >= starts_on),
    closed_on   date,
    closed_as   text CHECK (closed_as IN ('used', 'ended')),
    note        text CHECK (length(note) <= 300),
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CHECK ((closed_on IS NULL) = (closed_as IS NULL)),
    CHECK (used < amount OR closed_on IS NOT NULL)
);
CREATE INDEX debt_open ON possible.debt (ends_on, id) WHERE closed_on IS NULL;
CREATE INDEX debt_closed ON possible.debt (closed_on, id) WHERE closed_on IS NOT NULL;
CREATE INDEX debt_client ON possible.debt (client_id, id);
GRANT SELECT, INSERT, UPDATE (client_id, beneficiary, amount, used, security, security_is, starts_on, ends_on, closed_on, closed_as, note, version, change_id) ON possible.debt TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON possible.debt FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- How it stood after each change, so that the sum of an old day stays the same.
CREATE TABLE possible.step (
    debt_id   uuid NOT NULL REFERENCES possible.debt,
    version   integer NOT NULL,
    what      text NOT NULL CHECK (what IN ('written', 'changed', 'used', 'ended')),
    on_day    date NOT NULL,
    amount    platform.amount CHECK (amount > 0),
    open      platform.amount NOT NULL CHECK (open >= 0),
    security  platform.amount NOT NULL,
    ends_on   date NOT NULL,
    note      text,
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (debt_id, version),
    CHECK ((what = 'used') = (amount IS NOT NULL))
);
GRANT SELECT, INSERT ON possible.step TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON possible.step FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE VIEW report.possible_debts WITH (security_barrier) AS
SELECT d.id AS debt_id, 'P-' || d.number AS number, d.kind, d.client_id, d.office_id, d.beneficiary, d.currency, d.amount::numeric AS amount, d.used::numeric AS used,
    CASE WHEN d.closed_on IS NULL THEN (d.amount - d.used)::numeric ELSE 0 END AS can_still_come, d.security::numeric AS security, d.security_is, d.starts_on, d.ends_on, d.closed_on, d.closed_as
FROM possible.debt d WHERE (SELECT report.everywhere()) OR d.office_id = ANY (ARRAY(SELECT report.offices()));
GRANT SELECT ON report.possible_debts TO binas_report;
