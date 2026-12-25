-- Piece 2E, the second half: loans that change, loans that are paid back with
-- a new one, and loans that are lost.

ALTER TABLE loans.account DROP CONSTRAINT account_status_check;
ALTER TABLE loans.account ADD CONSTRAINT account_status_check CHECK (status IN ('active', 'closed', 'cancelled', 'written_off', 'sold'));
ALTER TABLE loans.account DROP CONSTRAINT account_check;
ALTER TABLE loans.account ADD CONSTRAINT account_ended CHECK ((status <> 'active') = (closed_on IS NOT NULL));
ALTER TABLE loans.account ADD COLUMN replaced_by uuid REFERENCES loans.account; -- the loan that paid it back
ALTER TABLE loans.account ADD COLUMN charged_off_on date;                       -- from then on only what is paid is income
ALTER TABLE loans.account ADD COLUMN claim platform.amount NOT NULL DEFAULT 0 CHECK (claim >= 0); -- still owed after it was written off
CREATE INDEX account_replaced ON loans.account (replaced_by) WHERE replaced_by IS NOT NULL;
CREATE INDEX account_lost ON loans.account (client_id) WHERE status = 'written_off';
GRANT UPDATE (replaced_by, charged_off_on, claim) ON loans.account TO binas_app;

-- What the client signed for new terms, and why.
ALTER TABLE loans.event ADD COLUMN reason text;
ALTER TABLE loans.event ADD COLUMN files uuid[] NOT NULL DEFAULT '{}';
GRANT INSERT (reason, files), UPDATE (reason, files) ON loans.event TO binas_app;

-- The older loans that an application pays back.
ALTER TABLE loans.application ADD COLUMN replaces uuid[] NOT NULL DEFAULT '{}';
GRANT UPDATE (replaces) ON loans.application TO binas_app;

-- What clients must hear about their loans. It is sent soon after it happened.
CREATE TABLE loans.tell (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id uuid NOT NULL,
    kind      text NOT NULL,
    fields    jsonb NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON loans.tell TO binas_app;

CREATE OR REPLACE VIEW loans.binding AS
    SELECT a.id AS application_id FROM loans.application a
    WHERE a.stage IN ('offer', 'ready') OR a.stage = 'paid' AND EXISTS (SELECT FROM loans.account l WHERE l.application_id = a.id AND (l.status = 'active' OR l.status = 'written_off' AND l.claim > 0));

-- With the loan itself, so that a loan that replaces it can leave it out.
CREATE OR REPLACE VIEW loans.promised AS
    SELECT a.id AS application_id, a.product_id, a.currency, a.sector, p.client_id, p.approved AS amount, p.monthly, p.insider, false AS guarantee, NULL::uuid AS loan_id
    FROM loans.application a JOIN loans.part p ON p.application_id = a.id
    WHERE a.stage IN ('offer', 'ready') AND p.answer IS DISTINCT FROM 'no' AND NOT EXISTS (SELECT FROM loans.account l WHERE l.application_id = a.id AND l.client_id = p.client_id)
    UNION ALL
    SELECT coalesce(l.application_id, l.id), l.product_id, l.currency, l.sector, l.client_id, (l.principal + l.to_come + l.costs_owed)::numeric(24, 6), l.monthly::numeric(24, 6), l.insider, false, l.id
    FROM loans.account l WHERE l.status = 'active'
    UNION ALL
    SELECT a.id, a.product_id, a.currency, NULL, g.client_id, g.amount, 0, false, true, NULL
    FROM loans.application a JOIN loans.guarantor g ON g.application_id = a.id
    WHERE g.answer = 'yes' AND a.stage IN ('offer', 'ready')
    UNION ALL
    -- A guarantee is never for more than what is still owed.
    SELECT a.id, a.product_id, a.currency, NULL, g.client_id, least(g.amount, o.owed)::numeric(24, 6), 0, false, true, NULL
    FROM loans.application a JOIN loans.guarantor g ON g.application_id = a.id
        CROSS JOIN LATERAL (SELECT sum(l.principal + l.to_come + l.costs_owed) AS owed FROM loans.account l WHERE l.application_id = a.id AND l.status = 'active') o
    WHERE g.answer = 'yes' AND a.stage = 'paid' AND o.owed > 0;
