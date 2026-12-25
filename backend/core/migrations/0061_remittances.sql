-- Piece 2F: money sent by name. A client pays in at one branch, and the
-- receiver fetches it at any branch with a reference and an ID paper. The
-- database keeps:
--   * it is paid once: to the receiver or back to the sender;
--   * the reference and the numbers of ID papers and phones are sealed. A
--     reference is found by a value that nobody can calculate without the key.

CREATE SCHEMA remittances;
GRANT USAGE ON SCHEMA remittances TO binas_app;

CREATE TABLE remittances.rule (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    most      platform.amount NOT NULL CHECK (most > 0),
    most_day  platform.amount NOT NULL CHECK (most_day >= most),
    fee       platform.amount NOT NULL CHECK (fee >= 0),
    percent   numeric(6, 4) NOT NULL CHECK (percent >= 0),
    days      integer NOT NULL CHECK (days BETWEEN 1 AND 365),
    reason    text NOT NULL CHECK (length(reason) <= 300),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (most, most_day, fee, percent, days, reason, version, change_id) ON remittances.rule TO binas_app;

CREATE TABLE remittances.remittance (
    id              uuid PRIMARY KEY,
    office_id       uuid NOT NULL REFERENCES organisation.office, -- where the sender stood
    user_id         uuid NOT NULL,
    account_id      uuid NOT NULL, -- it only shows who the sender is
    client_id       uuid NOT NULL,
    currency        text NOT NULL,
    amount          platform.amount NOT NULL CHECK (amount > 0),
    fee             platform.amount NOT NULL CHECK (fee >= 0),
    owed_id         uuid NOT NULL, -- the ledger account where it lies until it ends
    receipt         text NOT NULL,
    reference       bytea NOT NULL, -- sealed
    reference_found bytea NOT NULL CONSTRAINT reference_once UNIQUE,
    reference_end   text NOT NULL CHECK (length(reference_end) <= 4),
    receiver        text NOT NULL,
    phone           bytea,          -- sealed
    paper_found     bytea,          -- the ID number that the sender gave
    note            text,
    business_date   date NOT NULL,
    last_day        date NOT NULL CHECK (last_day >= business_date),
    held            boolean NOT NULL, -- somebody looks at the names first
    released        boolean NOT NULL DEFAULT false,
    state           text NOT NULL DEFAULT 'ready' CHECK (state IN ('ready', 'paid', 'returned')),
    version         integer NOT NULL DEFAULT 1,
    change_id       uuid NOT NULL REFERENCES platform.change,
    request_id      uuid,
    CHECK (NOT (held AND released)),
    CHECK (NOT (held AND state = 'paid'))
);
CREATE INDEX remittance_office ON remittances.remittance (office_id, id);
CREATE INDEX remittance_open ON remittances.remittance (id) WHERE state = 'ready';
CREATE INDEX remittance_held ON remittances.remittance (id) WHERE held AND state = 'ready';
CREATE INDEX remittance_client ON remittances.remittance (client_id, business_date);
CREATE INDEX remittance_request ON remittances.remittance (request_id) WHERE request_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (receiver, phone, paper_found, held, released, state, version) ON remittances.remittance TO binas_app;

-- How it ended. The key makes sure that there is one end.
CREATE TABLE remittances.ending (
    remittance_id uuid PRIMARY KEY REFERENCES remittances.remittance,
    entry_id      uuid NOT NULL UNIQUE,
    state         text NOT NULL CHECK (state IN ('paid', 'returned')),
    office_id     uuid NOT NULL REFERENCES organisation.office,
    user_id       uuid NOT NULL,
    receipt       text NOT NULL,
    name          text,
    paper_type    text,
    paper         bytea, -- sealed
    reason        text,
    fee_back      platform.amount NOT NULL DEFAULT 0 CHECK (fee_back >= 0),
    business_date date NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    request_id    uuid,
    CHECK ((state = 'paid') = (name IS NOT NULL AND paper_type IS NOT NULL AND paper IS NOT NULL)),
    CHECK ((state = 'returned') = (reason IS NOT NULL)),
    CHECK (state = 'returned' OR fee_back = 0)
);
CREATE INDEX ending_office ON remittances.ending (office_id, remittance_id);
CREATE INDEX ending_request ON remittances.ending (request_id) WHERE request_id IS NOT NULL;
GRANT SELECT, INSERT ON remittances.ending TO binas_app;

CREATE TRIGGER ended_stays BEFORE UPDATE ON remittances.remittance FOR EACH ROW WHEN (OLD.state <> 'ready') EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON remittances.remittance FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON remittances.rule FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON remittances.ending FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What reports read. A branch sees what it sent and what it paid.
CREATE VIEW report.remittances WITH (security_barrier) AS
SELECT r.id AS remittance_id, r.office_id, r.user_id, r.client_id, r.currency, r.amount::numeric AS amount, r.fee::numeric AS fee, r.receipt, r.reference_end, r.receiver, r.business_date, r.last_day, r.held, r.state,
    e.office_id AS end_office_id, e.user_id AS end_user_id, e.receipt AS end_receipt, e.business_date AS end_date, e.fee_back::numeric AS fee_back
FROM remittances.remittance r LEFT JOIN remittances.ending e ON e.remittance_id = r.id
WHERE (SELECT report.everywhere()) OR r.office_id IN (SELECT report.offices()) OR e.office_id IN (SELECT report.offices());
GRANT SELECT ON report.remittances TO binas_report;
