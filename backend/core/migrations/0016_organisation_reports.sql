-- What reports may read of the offices and the staff. Phone numbers are not
-- here. Each view shows only the offices of the person who runs the report.

CREATE VIEW report.organisation_offices WITH (security_barrier) AS
WITH RECURSIVE today AS (SELECT date FROM organisation.business_date),
place AS (
    SELECT DISTINCT ON (p.office_id) p.office_id, p.parent_id FROM organisation.office_place p, today WHERE p.from_date <= today.date
    ORDER BY p.office_id, p.from_date DESC),
tree AS (
    SELECT o.id, NULL::uuid AS parent_id, NULL::uuid AS district_id FROM organisation.office o WHERE NOT EXISTS (SELECT FROM organisation.office_place p WHERE p.office_id = o.id)
    UNION ALL
    SELECT p.office_id, p.parent_id, coalesce(t.district_id, p.office_id) FROM place p JOIN tree t ON t.id = p.parent_id)
SELECT o.id AS office_id, o.external_id AS code, o.name AS office, l.name AS level, t.parent_id, u.name AS belongs_to, t.district_id, d.name AS district, o.opened_on, o.closed_on
FROM organisation.office o JOIN organisation.level l ON l.id = o.level_id JOIN tree t ON t.id = o.id
    LEFT JOIN organisation.office u ON u.id = t.parent_id LEFT JOIN organisation.office d ON d.id = t.district_id
WHERE (SELECT report.everywhere()) OR o.id IN (SELECT report.offices());

CREATE VIEW report.organisation_staff WITH (security_barrier) AS
SELECT e.id AS employee_id, e.external_id AS code, e.first_name, e.last_name, e.office_id, e.loan_officer, e.joined_on, e.status
FROM organisation.employee e WHERE (SELECT report.everywhere()) OR e.office_id IN (SELECT report.offices());

CREATE VIEW report.organisation_business_date AS SELECT date FROM organisation.business_date;

GRANT SELECT ON report.organisation_offices, report.organisation_staff, report.organisation_business_date TO binas_report;
