-- What reports may read of loans. How a loan stands is that of the last day
-- end, or of the last change after it.

CREATE VIEW loans.reported AS
SELECT a.id AS loan_id, a.number, a.client_id, a.group_id, a.office_id, a.officer_id AS staff_id, a.product_id, a.currency, a.status, a.amount::numeric AS amount, a.principal::numeric AS principal, a.owed::numeric AS due,
    a.past::numeric AS late, a.accrued::numeric AS accrued, a.held::numeric AS paid_ahead, a.to_come::numeric AS not_paid_out, a.next_on, a.next_amount::numeric AS next_amount, a.last_on, a.late_days, a.group_days, a.late_most,
    a.paid_on, a.closed_on, a.charged_off_on, a.claim::numeric AS claim, a.purpose, a.sector, a.employer, a.insider, a.automatic, a.well_paid, a.replaced_by, a.contract ? 'Brought' AS brought, a.through AS as_of
FROM loans.account a;

-- As with clients, only one half runs.
CREATE VIEW report.loans_loans WITH (security_barrier) AS
SELECT * FROM loans.reported WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM loans.reported WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));

-- Each movement belongs to the office that had the loan on that day. Principal
-- and the others are above zero when the client owes less.
CREATE VIEW report.loans_movements WITH (security_barrier) AS
SELECT m.loan_id, coalesce(m.office_id, a.office_id) AS office_id, m.entry_id, m.kind, a.currency, m.amount::numeric AS amount, m.principal::numeric AS principal, m.interest::numeric AS interest, m.fees::numeric AS fees,
    m.penalties::numeric AS penalties, m.tax::numeric AS tax, m.balance::numeric AS balance, m.business_date, m.value_on, m.account_id, m.note, m.undoes IS NOT NULL AS takes_back,
    EXISTS (SELECT FROM loans.movement u WHERE u.loan_id = m.loan_id AND u.undoes = m.id) AS taken_back, uuid_extract_timestamp(m.id) AS booked_at
FROM loans.movement m JOIN loans.account a ON a.id = m.loan_id
WHERE (SELECT report.everywhere()) OR coalesce(m.office_id, a.office_id) IN (SELECT report.offices());
CREATE INDEX movement_day ON loans.movement USING brin (business_date);

GRANT SELECT ON report.loans_loans, report.loans_movements TO binas_report;
