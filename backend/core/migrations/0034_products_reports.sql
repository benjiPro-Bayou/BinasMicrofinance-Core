-- Names of products, surveys and all other settings for reports.
CREATE VIEW report.products_items AS
SELECT i.id AS item_id, i.kind, v.name AS item, v.status FROM products.item i JOIN products.version v ON v.item_id = i.id AND v.version = i.version;
GRANT SELECT ON report.products_items TO binas_report;

-- The extra fields of all records, one row for each value. The report program
-- may not read it, because nobody here knows the office of a client. The
-- modules that know it show a person's part of it.
CREATE VIEW report.products_extra_values AS
SELECT v.name AS data_table, v.content->>'belongs_to' AS belongs_to, x.record_id, x.row_id, f->>'name' AS field, x.content->>(f->>'key') AS value
FROM products.extra x JOIN products.item i ON i.id = x.table_id JOIN products.version v ON v.item_id = i.id AND v.version = i.version
    CROSS JOIN LATERAL jsonb_array_elements(v.content->'columns') f
WHERE x.content ? (f->>'key');
