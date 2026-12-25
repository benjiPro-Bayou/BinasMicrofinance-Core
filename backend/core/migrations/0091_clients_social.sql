-- Piece 2H: whom the institution reaches (16.10). A report about a year looks at
-- every client, so what it needs stands in columns of their own and in one
-- narrow index. The database works them out of the details by itself.

ALTER TABLE clients.client
    ADD gender text GENERATED ALWAYS AS (details->'person'->>'gender') STORED,
    ADD settlement text GENERATED ALWAYS AS (jsonb_path_query_first(details, '$.addresses[*] ? (@.type == "home" && @.current == true).settlement') #>> '{}') STORED;
CREATE INDEX client_social ON clients.client (office_id, active_on) INCLUDE (id, closed_on, born_on, gender, settlement) WHERE kind = 'person' AND active_on IS NOT NULL AND merged_into IS NULL;

-- Persons who are clients or were it: since when, and until when.
CREATE VIEW report.clients_social WITH (security_barrier) AS
SELECT id AS client_id, office_id, active_on, closed_on, born_on, gender, settlement FROM clients.client WHERE kind = 'person' AND active_on IS NOT NULL AND merged_into IS NULL AND (SELECT report.everywhere())
UNION ALL
SELECT id, office_id, active_on, closed_on, born_on, gender, settlement FROM clients.client WHERE kind = 'person' AND active_on IS NOT NULL AND merged_into IS NULL AND NOT (SELECT report.everywhere())
    AND office_id = ANY (ARRAY(SELECT report.offices()));

GRANT SELECT ON report.clients_social TO binas_report;
