-- What reports may read of surveys. Answers that were crossed out do not count.

CREATE VIEW report.surveys_taken WITH (security_barrier) AS
SELECT t.id AS taken_id, t.client_id, c.office_id, t.survey_id, i.item AS survey, t.taken_on, t.score, t.reading
FROM report.clients_clients c JOIN surveys.taken t ON t.client_id = c.client_id JOIN report.products_items i ON i.item_id = t.survey_id WHERE t.crossed_out IS NULL;

GRANT SELECT ON report.surveys_taken TO binas_report;
