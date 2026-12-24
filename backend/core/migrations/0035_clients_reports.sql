-- What reports may read of the clients. Phone, e-mail and the numbers of
-- papers are sealed and not here. Why a client has a risk level, and that a
-- name is like one on a watch list, stay with the compliance office.

CREATE VIEW clients.reported AS
SELECT id AS client_id, number, name AS client, kind, status, reason, office_id, staff_id, born_on, details->'person'->>'gender' AS gender, details->'person'->>'marital_status' AS marital_status,
    details->'person'->>'education' AS education, details->'person'->>'profession' AS profession, details->'company'->>'legal_form' AS legal_form,
    details->'company'->>'business_line' AS business_line, details->>'classification' AS classification, details->>'language' AS language, details->'work'->>'income_source' AS income_source,
    level, risk, incomplete AS data_missing, registered_on, active_on, closed_on, looked_on, check_on, paper_until
FROM clients.client WHERE status <> 'merged';

-- Only one half of these views runs. Who sees all offices reads the whole
-- table. Everybody else goes by the offices, so that a report about one branch
-- does not read the lines of millions of others.
CREATE VIEW report.clients_clients WITH (security_barrier) AS
SELECT * FROM clients.reported WHERE kind IN ('person', 'company') AND (SELECT report.everywhere())
UNION ALL
SELECT * FROM clients.reported WHERE kind IN ('person', 'company') AND NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));

CREATE VIEW report.clients_groups WITH (security_barrier) AS
SELECT client_id, number, client, kind, status, reason, office_id, staff_id, registered_on, closed_on FROM clients.reported WHERE kind IN ('group', 'center') AND (SELECT report.everywhere())
UNION ALL
SELECT client_id, number, client, kind, status, reason, office_id, staff_id, registered_on, closed_on FROM clients.reported WHERE kind IN ('group', 'center') AND NOT (SELECT report.everywhere())
    AND office_id = ANY (ARRAY(SELECT report.offices()));

-- How many clients there are, without counting them.
CREATE VIEW report.clients_numbers WITH (security_barrier) AS
SELECT office_id, kind, status, clients::integer AS clients FROM clients.total WHERE status <> 'merged' AND clients > 0 AND ((SELECT report.everywhere()) OR office_id IN (SELECT report.offices()));

CREATE VIEW report.clients_extra_fields WITH (security_barrier) AS
SELECT c.client_id, c.office_id, x.data_table, x.row_id, x.field, x.value FROM report.clients_clients c JOIN report.products_extra_values x ON x.record_id = c.client_id
UNION ALL
SELECT c.client_id, c.office_id, x.data_table, x.row_id, x.field, x.value FROM report.clients_groups c JOIN report.products_extra_values x ON x.record_id = c.client_id;

GRANT SELECT ON report.clients_clients, report.clients_groups, report.clients_numbers, report.clients_extra_fields TO binas_report;
