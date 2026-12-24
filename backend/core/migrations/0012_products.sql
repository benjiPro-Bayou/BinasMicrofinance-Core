-- Piece 1K: products, charges, taxes, credit rules, code lists and extra
-- fields. Each is a record with versions. A version is never changed, so a
-- loan or an account can keep the one it started with.

CREATE SCHEMA products;
GRANT USAGE ON SCHEMA products TO binas_app;

CREATE TABLE products.item (
    id         uuid CONSTRAINT item_pkey PRIMARY KEY,
    kind       text NOT NULL CHECK (kind ~ '^[a-z][a-z_]{1,40}$'),
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    short_name text CHECK (short_name ~ '^[A-Z0-9]{2,10}$'),
    -- The number of a product inside account numbers. It is never used again.
    code       integer CONSTRAINT item_code UNIQUE CHECK (code > 0),
    version    integer NOT NULL CHECK (version > 0)
);
CREATE UNIQUE INDEX item_name ON products.item (kind, lower(name));
-- All kinds of products share their short names.
CREATE UNIQUE INDEX item_short_name ON products.item (short_name);
GRANT SELECT, INSERT, UPDATE (name, short_name, version) ON products.item TO binas_app;

CREATE TABLE products.version (
    item_id    uuid NOT NULL REFERENCES products.item,
    version    integer NOT NULL CHECK (version > 0),
    name       text NOT NULL,
    short_name text,
    status     text NOT NULL CHECK (status IN ('draft', 'active', 'closed')),
    starts_on  date NOT NULL,
    content    jsonb NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    -- What the maker saw when the rule was tried on a sample account.
    tested     jsonb,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT version_pkey PRIMARY KEY (item_id, version)
);
GRANT SELECT, INSERT ON products.version TO binas_app;

-- What a version points to, so nothing that is in use can go.
CREATE TABLE products.uses_item (
    item_id uuid NOT NULL,
    version integer NOT NULL,
    used_id uuid NOT NULL REFERENCES products.item,
    PRIMARY KEY (item_id, version, used_id),
    FOREIGN KEY (item_id, version) REFERENCES products.version
);
CREATE INDEX uses_item_used ON products.uses_item (used_id);
CREATE TABLE products.uses_account (
    item_id    uuid NOT NULL,
    version    integer NOT NULL,
    account_id uuid NOT NULL REFERENCES ledger.account,
    PRIMARY KEY (item_id, version, account_id),
    FOREIGN KEY (item_id, version) REFERENCES products.version
);
CREATE INDEX uses_account_used ON products.uses_account (account_id);
GRANT SELECT, INSERT ON products.uses_item, products.uses_account TO binas_app;

-- The values of extra fields. A data table has one row or many for a record.
CREATE TABLE products.extra (
    table_id  uuid NOT NULL REFERENCES products.item,
    record_id uuid NOT NULL,
    row_id    uuid NOT NULL, -- the record itself when it has one row only
    content   jsonb NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT extra_pkey PRIMARY KEY (table_id, record_id, row_id)
);
CREATE INDEX extra_of ON products.extra (record_id);
GRANT SELECT, INSERT, UPDATE (content, version, change_id) ON products.extra TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['version', 'uses_item', 'uses_account'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON products.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
        EXECUTE format('CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON products.%I FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;
