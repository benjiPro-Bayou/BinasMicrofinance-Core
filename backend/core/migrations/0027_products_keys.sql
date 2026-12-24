-- Forms of the system find their code lists by a key. The name of a list can
-- be changed, its key not.
ALTER TABLE products.item ADD key text CHECK (key ~ '^[a-z_]{1,40}$');
CREATE UNIQUE INDEX item_key ON products.item (key) WHERE key IS NOT NULL;

UPDATE products.item i SET key = k.key
FROM (VALUES ('Gender', 'gender'), ('Client classification', 'classification'), ('Income source', 'income_source'), ('Loan purpose', 'purpose'),
    ('Guarantor relationship', 'guarantor'), ('Write off reason', 'write_off')) k(name, key)
WHERE i.kind = 'code_list' AND i.name = k.name;
