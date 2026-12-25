-- What client accounts hold, for the report views of the modules that know
-- whose they are. The report program may not read it by itself.
CREATE VIEW report.ledger_customers AS
SELECT c.id AS customer_id, c.account_id AS ledger_account_id, c.office_id, c.currency, c.status, c.held::numeric AS held,
    (c.balance + coalesce((SELECT sum(b.amount) FROM ledger.busy_amount b WHERE b.customer_id = c.id), 0))::numeric AS balance
FROM ledger.customer_account c;

-- The accounts of the ledger that hold the money of clients, against the sum
-- of the client accounts. A difference is money that belongs to nobody yet,
-- such as opening balances whose clients were not loaded.
CREATE VIEW report.ledger_client_money WITH (security_barrier) AS
WITH clients AS (
    SELECT c.account_id, c.office_id, c.currency, count(*) FILTER (WHERE c.status = 'open') AS accounts, sum(CASE WHEN c.credit_side THEN c.balance ELSE -c.balance END) AS amount
    FROM ledger.customer_account c WHERE (SELECT report.everywhere()) OR c.office_id IN (SELECT report.offices()) GROUP BY 1, 2, 3),
busy AS (
    SELECT c.account_id, c.office_id, c.currency, sum(CASE WHEN c.credit_side THEN b.amount ELSE -b.amount END) AS amount
    FROM ledger.busy_amount b JOIN ledger.customer_account c ON c.id = b.customer_id WHERE (SELECT report.everywhere()) OR c.office_id IN (SELECT report.offices()) GROUP BY 1, 2, 3),
books AS (
    SELECT t.account_id, t.office_id, t.currency, sum(t.credit - t.debit) AS amount
    FROM (SELECT account_id, office_id, currency, debit, credit FROM ledger.account_total UNION ALL SELECT account_id, office_id, currency, debit, credit FROM ledger.uncounted) t
    WHERE t.account_id IN (SELECT account_id FROM ledger.customer_account GROUP BY account_id) AND ((SELECT report.everywhere()) OR t.office_id IN (SELECT report.offices())) GROUP BY 1, 2, 3)
SELECT k.office_id, k.account_id, a.code, a.name AS account, k.currency, coalesce(c.accounts, 0)::integer AS client_accounts,
    k.amount::numeric AS in_ledger, (coalesce(c.amount, 0) + coalesce(b.amount, 0))::numeric AS with_clients
FROM books k JOIN ledger.account a ON a.id = k.account_id LEFT JOIN clients c USING (account_id, office_id, currency) LEFT JOIN busy b USING (account_id, office_id, currency);

GRANT SELECT ON report.ledger_client_money TO binas_report;
