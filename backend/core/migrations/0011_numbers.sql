-- Piece 1J: the numbers of accounts, clients and receipts. The database keeps:
--   * a number is never given twice, also after its account is closed;
--   * the code of an office is never given to another office;
--   * a format is never changed: a new one follows it.

CREATE SCHEMA numbers;
GRANT USAGE ON SCHEMA numbers TO binas_app;

CREATE TABLE numbers.format (
    kind      text NOT NULL CHECK (kind IN ('savings', 'loan', 'share', 'client', 'company', 'virtual', 'receipt')),
    version   integer NOT NULL CHECK (version > 0),
    starts_on date NOT NULL,
    format    jsonb NOT NULL CHECK (jsonb_typeof(format) = 'object'),
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (kind, version)
);
GRANT SELECT, INSERT ON numbers.format TO binas_app;

-- The number that stands for an office inside other numbers. An office can have
-- several; new numbers use the first that is not full.
CREATE TABLE numbers.office_code (
    code      integer CONSTRAINT office_code_pkey PRIMARY KEY CHECK (code BETWEEN 1 AND 99999999),
    office_id uuid NOT NULL REFERENCES organisation.office,
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX office_code_of ON numbers.office_code (office_id, code);
GRANT SELECT, INSERT ON numbers.office_code TO binas_app;

-- The last running number, for each place where it starts again.
CREATE TABLE numbers.counter (
    parts        text NOT NULL, -- how the number is built, such as "office4 product2 running6 check1"
    place        text NOT NULL, -- where it counts, such as "12 1": office code 12, product 1
    office_code  integer REFERENCES numbers.office_code,
    product_code integer,
    last         bigint NOT NULL CHECK (last > 0),
    PRIMARY KEY (parts, place)
) WITH (fillfactor = 80);
GRANT SELECT, INSERT, UPDATE (last) ON numbers.counter TO binas_app;

-- Every number of an account or a client, also the ones from an old system.
-- Receipts are not here: they are many, and their table keeps them apart.
CREATE TABLE numbers.given (
    family    text NOT NULL CHECK (family IN ('account', 'client')),
    number    text NOT NULL CHECK (number ~ '^[0-9A-Z]{3,34}$'),
    kind      text NOT NULL CHECK (kind IN ('savings', 'loan', 'share', 'client', 'company', 'virtual')),
    record_id uuid NOT NULL,
    old       boolean NOT NULL, -- it comes from another system
    change_id uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT number_once PRIMARY KEY (family, number)
);
CREATE INDEX given_to ON numbers.given (record_id);
GRANT SELECT, INSERT ON numbers.given TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['format', 'office_code', 'given'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON numbers.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
        EXECUTE format('CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON numbers.%I FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;

CREATE FUNCTION numbers.only_forward() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.last <= OLD.last THEN
        RAISE EXCEPTION 'a running number only goes forward' USING ERRCODE = 'check_violation', CONSTRAINT = 'only_forward';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER only_forward BEFORE UPDATE ON numbers.counter FOR EACH ROW EXECUTE FUNCTION numbers.only_forward();
