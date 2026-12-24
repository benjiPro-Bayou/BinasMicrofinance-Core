-- What reports may read of the ledger.

CREATE VIEW report.ledger_accounts AS
SELECT a.id AS account_id, a.code, a.name AS account, a.kind, a.header, p.code AS belongs_to, a.tag, a.status
FROM ledger.account a LEFT JOIN ledger.account p ON p.id = a.parent_id;

-- The sums of each day. What the background has not counted yet is in them.
CREATE VIEW report.ledger_days WITH (security_barrier) AS
SELECT t.business_date, t.office_id, t.account_id, a.code, a.name AS account, a.kind, t.currency, t.debit::numeric AS debit, t.credit::numeric AS credit
FROM (SELECT business_date, office_id, account_id, currency, debit, credit FROM ledger.day_total
    UNION ALL SELECT business_date, office_id, account_id, currency, debit, credit FROM ledger.uncounted) t JOIN ledger.account a ON a.id = t.account_id
WHERE (SELECT report.everywhere()) OR t.office_id IN (SELECT report.offices());

CREATE VIEW report.ledger_lines WITH (security_barrier) AS
SELECT l.entry_id, e.number AS entry, l.number AS line, l.business_date, l.office_id, l.account_id, a.code, a.name AS account, a.kind, l.currency,
    l.debit::numeric AS debit, l.credit::numeric AS credit, e.kind AS made, e.source, e.reference, e.comment, uuid_extract_timestamp(e.id) AS booked_at
FROM ledger.line l JOIN ledger.entry e ON e.id = l.entry_id JOIN ledger.account a ON a.id = l.account_id
WHERE (SELECT report.everywhere()) OR l.office_id IN (SELECT report.offices());

GRANT SELECT ON report.ledger_accounts, report.ledger_days, report.ledger_lines TO binas_report;
