-- What reports may read of vaults and drawers. A line without a turn belongs to
-- the vault of its office.
CREATE VIEW report.cash_turns WITH (security_barrier) AS
SELECT t.id AS turn_id, d.name AS drawer, t.office_id, t.user_id, t.business_date, t.state, uuid_extract_timestamp(t.id) AS opened_at, t.closed_at, t.closed_by
FROM cash.turn t JOIN cash.drawer d ON d.id = t.drawer_id WHERE (SELECT report.everywhere()) OR t.office_id IN (SELECT report.offices());

CREATE VIEW report.cash_lines WITH (security_barrier) AS
SELECT l.turn_id, l.office_id, l.number, l.business_date, l.kind, l.currency, l.amount::numeric AS amount, l.after::numeric AS after, l.reference, l.user_id, uuid_extract_timestamp(l.id) AS booked_at
FROM cash.line l WHERE (SELECT report.everywhere()) OR l.office_id IN (SELECT report.offices());

CREATE VIEW report.cash_counts WITH (security_barrier) AS
SELECT c.turn_id, c.office_id, c.business_date, c.currency, c.counted::numeric AS counted, c.expected::numeric AS expected, c.kind = 'booked' AS booked, c.reason, c.user_id, uuid_extract_timestamp(c.id) AS counted_at
FROM cash.count c WHERE (SELECT report.everywhere()) OR c.office_id IN (SELECT report.offices());

GRANT SELECT ON report.cash_turns, report.cash_lines, report.cash_counts TO binas_report;
