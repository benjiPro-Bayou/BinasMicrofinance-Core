-- Extra fields in reports: one row for each value. The fields of an office
-- follow the offices of the person; the others show only to somebody who sees
-- the whole institution, because this module does not know their office.

CREATE VIEW report.products_extra_fields WITH (security_barrier) AS
SELECT v.name AS data_table, v.content->>'belongs_to' AS belongs_to, x.record_id, x.row_id, f->>'name' AS field, x.content->>(f->>'key') AS value
FROM products.extra x JOIN products.item i ON i.id = x.table_id JOIN products.version v ON v.item_id = i.id AND v.version = i.version
    CROSS JOIN LATERAL jsonb_array_elements(v.content->'columns') f
WHERE x.content ? (f->>'key')
    AND ((SELECT report.everywhere()) OR v.content->>'belongs_to' = 'office' AND x.record_id IN (SELECT report.offices()));

GRANT SELECT ON report.products_extra_fields TO binas_report;
