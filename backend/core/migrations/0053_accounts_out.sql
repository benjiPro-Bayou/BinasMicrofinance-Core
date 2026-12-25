-- Piece 2D: what a client takes out is counted against limits. Only movements
-- with which money goes to somebody else have these columns: a withdrawal, or
-- a transfer to another client. The branches are those of that moment.
ALTER TABLE accounts.movement
    ADD COLUMN channel   text CHECK (channel IN ('teller', 'standing', 'app', 'web', 'field', 'agent', 'card', 'partner')),
    ADD COLUMN cash      boolean,
    ADD COLUMN home_id   uuid,  -- the branch of the client
    ADD COLUMN office_id uuid,  -- where it was paid out
    ADD CONSTRAINT movement_out CHECK (num_nulls(channel, cash, home_id, office_id) IN (0, 4));
CREATE INDEX movement_home ON accounts.movement (home_id, business_date) WHERE channel IS NOT NULL;
CREATE INDEX movement_office ON accounts.movement (office_id, business_date) WHERE channel IS NOT NULL;
GRANT INSERT (channel, cash, home_id, office_id) ON accounts.movement TO binas_app;

-- For the report of cash above the limit of the National Bank.
CREATE VIEW report.accounts_out WITH (security_barrier) AS
SELECT m.entry_id, m.account_id, a.client_id, m.home_id, m.office_id, m.channel, m.cash, a.currency, (-m.amount)::numeric AS amount, m.business_date, m.receipt,
    uuid_extract_timestamp(m.id) AS booked_at
FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id
WHERE m.channel IS NOT NULL AND m.undoes IS NULL AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)
    AND ((SELECT report.everywhere()) OR m.home_id IN (SELECT report.offices()));
GRANT SELECT ON report.accounts_out TO binas_report;
