-- What reports may read of savings and deposits. Why an order stops an account
-- stays with the compliance office.

CREATE VIEW accounts.reported AS
SELECT a.id AS account_id, a.number, a.kind, a.client_id, a.office_id, a.staff_id, a.product_id, a.currency, a.status, a.signing, c.balance, c.held,
    a.unclaimed::numeric AS unclaimed, a.overdraft::numeric AS overdraft, a.opened_on, a.active_on, a.closed_on, a.used_on, a.brought_on, a.reason
FROM accounts.account a JOIN report.ledger_customers c ON c.customer_id = a.id;

-- As with clients, only one half runs.
CREATE VIEW report.accounts_accounts WITH (security_barrier) AS
SELECT * FROM accounts.reported WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM accounts.reported WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));

-- Each round of a deposit. The one that runs or waits is the present one.
CREATE VIEW report.accounts_terms WITH (security_barrier) AS
SELECT t.account_id, a.office_id, t.round, t.status IN ('pending', 'open', 'waits') AS present, t.amount::numeric AS amount, t.every, t.every_unit, t.length, t.unit, t.rate - t.less AS rate,
    t.on_end, t.status, t.from_on, t.until_on, t.pay_on, cardinality(t.late_parts) AS late_parts, t.ended_on
FROM accounts.term t JOIN report.accounts_accounts a ON a.account_id = t.account_id;

CREATE VIEW report.accounts_movements WITH (security_barrier) AS
SELECT m.account_id, a.office_id, m.entry_id, m.kind, m.amount::numeric AS amount, m.balance::numeric AS balance, a.currency, m.business_date, m.value_on, m.payment_type AS payment_type_id,
    m.charge_id, m.receipt, m.reference, m.undoes IS NOT NULL AS takes_back, uuid_extract_timestamp(m.id) AS booked_at
FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id
WHERE (SELECT report.everywhere()) OR a.office_id IN (SELECT report.offices());
-- Movements lie in the order of the days, so a small index finds a day.
CREATE INDEX movement_day ON accounts.movement USING brin (business_date);

CREATE VIEW report.accounts_charges WITH (security_barrier) AS
SELECT d.account_id, a.office_id, d.charge_id, a.currency, d.due_on, d.amount::numeric AS amount, d.total::numeric AS with_tax, d.status, d.ended_on
FROM accounts.due d JOIN accounts.account a ON a.id = d.account_id WHERE (SELECT report.everywhere()) OR a.office_id IN (SELECT report.offices());

CREATE VIEW report.accounts_stops WITH (security_barrier) AS
SELECT s.account_id, a.office_id, s.source, s.what, s.amount::numeric AS amount, CASE WHEN s.source <> 'order' THEN s.reason END AS reason, s.from_on, s.until_on, s.ended_on
FROM accounts.stop s JOIN accounts.account a ON a.id = s.account_id WHERE (SELECT report.everywhere()) OR a.office_id IN (SELECT report.offices());

CREATE VIEW report.accounts_standing WITH (security_barrier) AS
SELECT s.id AS standing_id, s.account_id, a.office_id, s.to_id, s.name, s.amount::numeric AS amount, a.currency, s.every, s.unit, s.first_on, s.until_on, s.status, s.due_on
FROM accounts.standing s JOIN accounts.account a ON a.id = s.account_id WHERE (SELECT report.everywhere()) OR a.office_id IN (SELECT report.offices());

GRANT SELECT ON report.accounts_accounts, report.accounts_terms, report.accounts_movements, report.accounts_charges, report.accounts_stops, report.accounts_standing TO binas_report;
