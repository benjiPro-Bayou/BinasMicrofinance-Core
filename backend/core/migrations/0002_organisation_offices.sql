-- Piece 1D: the institution, office levels, offices, staff, countries,
-- currencies, holidays, funds, payment types and settings.
--
-- Every record has a version. A form that was opened before somebody else
-- saved the same record is refused instead of writing over that work.

-- Older programs only read the code, the decimals and the rounding, so they
-- still work with the new columns.
ALTER TABLE organisation.currency
    ADD COLUMN symbol    text NOT NULL DEFAULT '' CHECK (length(symbol) <= 8),
    -- The smallest amount that can be paid in cash, for example 0.05.
    ADD COLUMN cash_step platform.amount CHECK (cash_step > 0),
    ADD COLUMN uses      text[] NOT NULL DEFAULT '{}'
        CHECK (uses <@ ARRAY['exchange', 'savings', 'deposits', 'loans', 'payments']),
    -- Notes and coins for the cash count, the largest first.
    ADD COLUMN notes     numeric[] NOT NULL DEFAULT '{}' CHECK (array_position(notes, NULL) IS NULL),
    ADD COLUMN status    text NOT NULL DEFAULT 'active' CHECK (status IN ('draft', 'active', 'inactive')),
    ADD COLUMN version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    ADD CONSTRAINT cash_step_fits CHECK (cash_step = trunc(cash_step, decimals));

-- What the ledger will be counted in must stay: a currency that was ever
-- active keeps its decimals and rounding.
CREATE FUNCTION organisation.keep_currency() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.code <> OLD.code OR (OLD.status <> 'draft'
        AND (NEW.decimals <> OLD.decimals OR NEW.rounding <> OLD.rounding OR NEW.status = 'draft')) THEN
        RAISE EXCEPTION 'currency % was in use; its decimals and rounding stay', OLD.code
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'currency_in_use';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER keep_currency BEFORE UPDATE ON organisation.currency
    FOR EACH ROW EXECUTE FUNCTION organisation.keep_currency();

-- A country with its rules. New countries come from the portal, never from a
-- release. The lists in rules are checked by the program.
CREATE TABLE organisation.country (
    code          text PRIMARY KEY CHECK (code ~ '^[A-Z]{2}$'),
    name          text NOT NULL CHECK (name <> ''),
    base_currency text NOT NULL REFERENCES organisation.currency,
    status        text NOT NULL CHECK (status IN ('draft', 'active')),
    rules         jsonb NOT NULL CHECK (jsonb_typeof(rules) = 'object'),
    version       integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change
);

-- Tax and pension from a date. Older dates stay, because an old calculation
-- must give the same result again.
CREATE TABLE organisation.country_tax (
    country_code text NOT NULL REFERENCES organisation.country,
    valid_from   date NOT NULL,
    rules        jsonb NOT NULL CHECK (jsonb_typeof(rules) = 'object'),
    version      integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (country_code, valid_from)
);

CREATE TABLE organisation.institution (
    only_row       boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    name           text NOT NULL CHECK (name <> ''),
    -- For the joint reports of offices in several countries.
    group_currency text NOT NULL REFERENCES organisation.currency,
    version        integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id      uuid NOT NULL REFERENCES platform.change
);

-- Level 1 is the top. A new level can be put between two others; the ones
-- below it move down together, so the order of existing levels never turns.
CREATE TABLE organisation.level (
    id           uuid PRIMARY KEY,
    position     smallint NOT NULL CHECK (position BETWEEN 1 AND 20),
    name         text NOT NULL CHECK (name <> ''),
    holds_clients boolean NOT NULL,
    version      integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT level_position UNIQUE (position) DEFERRABLE INITIALLY IMMEDIATE,
    CONSTRAINT top_has_no_clients CHECK (position > 1 OR NOT holds_clients)
);
CREATE UNIQUE INDEX level_name ON organisation.level (lower(name));

CREATE TABLE organisation.office (
    id           uuid PRIMARY KEY,
    level_id     uuid NOT NULL REFERENCES organisation.level,
    country_code text NOT NULL REFERENCES organisation.country,
    name         text NOT NULL CHECK (name <> ''),
    -- The short code people use, such as BLE. A closed office keeps it.
    external_id  text NOT NULL CHECK (external_id ~ '^[A-Z0-9][A-Z0-9-]{0,19}$'),
    opened_on    date NOT NULL,
    closed_on    date CHECK (closed_on >= opened_on),
    -- Address, phone, services and hours; shown, never calculated with.
    details      jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(details) = 'object'),
    version      integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT office_code UNIQUE (external_id)
);
CREATE INDEX office_name ON organisation.office (lower(name), id);
CREATE INDEX office_level ON organisation.office (level_id);

-- To which office an office belongs, from which date. The top office has no
-- row; the first row of any other starts in 1900, so an opening date can be
-- corrected. Past rows stay, so a report of last year shows the old district.
CREATE TABLE organisation.office_place (
    office_id uuid NOT NULL REFERENCES organisation.office,
    from_date date NOT NULL,
    parent_id uuid NOT NULL REFERENCES organisation.office CHECK (parent_id <> office_id),
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (office_id, from_date)
);
CREATE INDEX office_place_parent ON organisation.office_place (parent_id);

-- An office belongs to an office of a higher level. Because levels never turn
-- around, no office can end up below itself.
CREATE FUNCTION organisation.check_place() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM organisation.office o
        JOIN organisation.level l ON l.id = o.level_id
        JOIN organisation.office p ON p.id = NEW.parent_id
        JOIN organisation.level pl ON pl.id = p.level_id
        WHERE o.id = NEW.office_id AND pl.position < l.position AND p.closed_on IS NULL
    ) THEN
        RAISE EXCEPTION 'an office belongs to an open office of a higher level'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'office_place_level';
    END IF;
    IF NEW.from_date <= (SELECT date FROM organisation.business_date)
        AND EXISTS (SELECT FROM organisation.office_place WHERE office_id = NEW.office_id) THEN
        RAISE EXCEPTION 'an office moves on a later business date'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'office_place_later';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER check_place BEFORE INSERT OR UPDATE ON organisation.office_place
    FOR EACH ROW EXECUTE FUNCTION organisation.check_place();

-- The level decides about the place in the tree, so it stays.
CREATE FUNCTION organisation.keep_office() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.level_id <> OLD.level_id OR NEW.country_code <> OLD.country_code THEN
        RAISE EXCEPTION 'the level and country of an office stay'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'office_stays';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER keep_office BEFORE UPDATE ON organisation.office
    FOR EACH ROW EXECUTE FUNCTION organisation.keep_office();

CREATE FUNCTION organisation.keep_levels() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (
        SELECT FROM organisation.office_place p
        JOIN organisation.office o ON o.id = p.office_id JOIN organisation.level l ON l.id = o.level_id
        JOIN organisation.office u ON u.id = p.parent_id JOIN organisation.level ul ON ul.id = u.level_id
        WHERE ul.position >= l.position
    ) THEN
        RAISE EXCEPTION 'the order of the levels stays'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'level_order';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER keep_levels AFTER UPDATE OF position ON organisation.level
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION organisation.keep_levels();

-- The place of each office on one date.
CREATE FUNCTION organisation.places(on_date date) RETURNS TABLE (office_id uuid, parent_id uuid)
LANGUAGE sql STABLE AS $$
    SELECT DISTINCT ON (p.office_id) p.office_id, p.parent_id
    FROM organisation.office_place p WHERE p.from_date <= on_date
    ORDER BY p.office_id, p.from_date DESC
$$;

-- An office and all offices below it on one date. Limits, blocks, reports and
-- the rights of users work with this list.
CREATE FUNCTION organisation.office_and_below(top uuid, on_date date) RETURNS TABLE (office_id uuid)
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE place AS MATERIALIZED (SELECT * FROM organisation.places(on_date)),
    tree AS (
        SELECT top AS office_id
        UNION ALL
        SELECT place.office_id FROM tree JOIN place ON place.parent_id = tree.office_id
    )
    SELECT office_id FROM tree
$$;

-- An office and all offices above it, the nearest first.
CREATE FUNCTION organisation.office_and_above(bottom uuid, on_date date) RETURNS TABLE (office_id uuid, steps integer)
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE tree AS (
        SELECT bottom AS office_id, 0 AS steps
        UNION ALL
        SELECT up.parent_id, tree.steps + 1
        FROM tree CROSS JOIN LATERAL (
            SELECT p.parent_id FROM organisation.office_place p
            WHERE p.office_id = tree.office_id AND p.from_date <= on_date
            ORDER BY p.from_date DESC LIMIT 1
        ) up
    )
    SELECT office_id, steps FROM tree
$$;

-- The phone number is sealed. The search value finds it without opening it.
CREATE TABLE organisation.employee (
    id            uuid PRIMARY KEY,
    office_id     uuid NOT NULL REFERENCES organisation.office,
    first_name    text NOT NULL CHECK (first_name <> ''),
    last_name     text NOT NULL CHECK (last_name <> ''),
    loan_officer  boolean NOT NULL,
    mobile        bytea,
    mobile_search bytea,
    joined_on     date NOT NULL,
    external_id   text CHECK (external_id <> ''),
    status        text NOT NULL CHECK (status IN ('active', 'inactive')),
    version       integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT mobile_complete CHECK (num_nulls(mobile, mobile_search) IN (0, 2)),
    CONSTRAINT employee_code UNIQUE (external_id)
);
CREATE INDEX employee_name ON organisation.employee (lower(first_name || ' ' || last_name), id);
CREATE INDEX employee_office ON organisation.employee (office_id);
CREATE INDEX employee_mobile ON organisation.employee (mobile_search);
ALTER TABLE organisation.office ADD COLUMN manager_id uuid REFERENCES organisation.employee;

-- Where the money for loans comes from.
CREATE TABLE organisation.fund (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (name <> ''),
    external_id text CHECK (external_id <> ''),
    status      text NOT NULL CHECK (status IN ('active', 'inactive')),
    version     integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT fund_code UNIQUE (external_id)
);
CREATE UNIQUE INDEX fund_name ON organisation.fund (lower(name));

CREATE TABLE organisation.payment_type (
    id          uuid PRIMARY KEY,
    code        text NOT NULL CHECK (code ~ '^[A-Z0-9]{2,10}$'),
    name        text NOT NULL CHECK (name <> ''),
    description text NOT NULL DEFAULT '',
    is_cash     boolean NOT NULL,
    position    smallint NOT NULL CHECK (position BETWEEN 1 AND 999),
    status      text NOT NULL CHECK (status IN ('active', 'inactive')),
    version     integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT payment_type_code UNIQUE (code)
);
CREATE UNIQUE INDEX payment_type_name ON organisation.payment_type (lower(name));

-- Days on which an office and all offices below it are closed.
CREATE TABLE organisation.holiday (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (name <> ''),
    description text NOT NULL DEFAULT '',
    first_day   date NOT NULL,
    last_day    date NOT NULL CHECK (last_day BETWEEN first_day AND first_day + 60),
    -- Where a payment goes that falls due on one of these days.
    moves_to    text NOT NULL CHECK (moves_to IN ('next_working_day', 'next_installment', 'chosen_date')),
    chosen_date date CHECK (chosen_date > last_day),
    office_id   uuid NOT NULL REFERENCES organisation.office,
    status      text NOT NULL CHECK (status IN ('active', 'inactive')),
    version     integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT chosen_date_only_then CHECK ((moves_to = 'chosen_date') = (chosen_date IS NOT NULL))
);
CREATE INDEX holiday_days ON organisation.holiday (first_day, last_day);

-- Switches and values. Which ones exist, and their kind, is in the program.
CREATE TABLE organisation.setting (
    name      text PRIMARY KEY CHECK (name ~ '^[a-z][a-z0-9_]{1,59}$'),
    value     jsonb NOT NULL,
    version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);

GRANT SELECT, INSERT, UPDATE ON organisation.currency, organisation.country, organisation.country_tax,
    organisation.institution, organisation.level, organisation.office, organisation.employee, organisation.fund,
    organisation.payment_type, organisation.holiday, organisation.setting TO binas_app;
-- Only a move that has not started yet can be taken back; the program checks
-- that against the business date and the rule below against the day itself.
GRANT SELECT, INSERT, DELETE ON organisation.office_place TO binas_app;

CREATE FUNCTION organisation.keep_past_places() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.from_date <= (SELECT date FROM organisation.business_date) THEN
        RAISE EXCEPTION 'a place that has started stays'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'place_started';
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER keep_past_places BEFORE DELETE ON organisation.office_place
    FOR EACH ROW EXECUTE FUNCTION organisation.keep_past_places();
