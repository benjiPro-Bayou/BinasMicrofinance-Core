-- The names of users, for reports about payments and cash. Nothing else of a
-- user is for reports.
CREATE VIEW report.access_users WITH (security_barrier) AS
SELECT u.id AS user_id, u.first_name || ' ' || u.last_name AS name, u.office_id
FROM access.user_account u WHERE (SELECT report.everywhere()) OR u.office_id IN (SELECT report.offices());
GRANT SELECT ON report.access_users TO binas_report;
