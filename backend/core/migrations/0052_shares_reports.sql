-- What reports may read of member shares.
CREATE VIEW report.shares_accounts WITH (security_barrier) AS
SELECT a.id AS account_id, a.number, a.client_id, a.office_id, a.product_id, a.currency, a.status, a.shares, c.balance AS paid, a.opened_on, a.closed_on
FROM shares.account a JOIN report.ledger_customers c ON c.customer_id = a.id WHERE (SELECT report.everywhere()) OR a.office_id IN (SELECT report.offices());

CREATE VIEW report.shares_dividends WITH (security_barrier) AS
SELECT p.dividend_id, p.account_id, p.office_id, d.product_id, d.currency, d.from_on, d.until_on, p.share_days, p.gross::numeric AS gross, (p.gross - p.net)::numeric AS tax, p.net::numeric AS net, p.status, p.paid_on
FROM shares.payout p JOIN shares.dividend d ON d.id = p.dividend_id WHERE (SELECT report.everywhere()) OR p.office_id IN (SELECT report.offices());

GRANT SELECT ON report.shares_accounts, report.shares_dividends TO binas_report;
