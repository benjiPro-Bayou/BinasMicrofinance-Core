-- Piece 2F: cash. Each office has a vault, and cashiers have drawers. The
-- database keeps:
--   * the cash of a place moves only with a line, in the same transaction, and
--     never below what is there and not promised to somebody else;
--   * one person has one open drawer, and a drawer is open for one person;
--   * nothing more happens in a drawer that is closed.

CREATE SCHEMA cash;
GRANT USAGE ON SCHEMA cash TO binas_app;

CREATE TABLE cash.drawer (
    id        uuid PRIMARY KEY,
    office_id uuid NOT NULL REFERENCES organisation.office,
    name      text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    note      text CHECK (length(note) <= 300),
    most      jsonb NOT NULL CHECK (jsonb_typeof(most) = 'object'), -- currency: most cash that may lie in it
    status    text NOT NULL CHECK (status IN ('active', 'disabled')),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX drawer_name ON cash.drawer (office_id, lower(name));
GRANT SELECT, INSERT, UPDATE (name, note, most, status, version, change_id) ON cash.drawer TO binas_app;

-- Who works at a drawer, and on which days.
CREATE TABLE cash.cashier (
    id        uuid PRIMARY KEY,
    drawer_id uuid NOT NULL REFERENCES cash.drawer,
    user_id   uuid NOT NULL,
    starts_on date NOT NULL,
    ends_on   date NOT NULL CHECK (ends_on >= starts_on),
    note      text CHECK (length(note) <= 300),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX cashier_drawer ON cash.cashier (drawer_id, ends_on);
CREATE INDEX cashier_user ON cash.cashier (user_id, ends_on);
GRANT SELECT, INSERT, UPDATE (starts_on, ends_on, note, version, change_id) ON cash.cashier TO binas_app;

-- One row for each office that has cash. Whoever opens a drawer or moves cash
-- holds it shared, whoever closes the day holds it alone.
CREATE TABLE cash.vault (
    office_id  uuid PRIMARY KEY REFERENCES organisation.office,
    closed_day date,         -- the last business date that was closed
    closed_at  timestamptz,
    closed_by  uuid
);
GRANT SELECT, INSERT, UPDATE (closed_day, closed_at, closed_by) ON cash.vault TO binas_app;

-- The last business date that is over for the whole institution.
CREATE TABLE cash.day_over (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    date     date NOT NULL
);
INSERT INTO cash.day_over (date) VALUES ('1900-01-01');
GRANT SELECT, UPDATE (date) ON cash.day_over TO binas_app;

-- A drawer from the opening to the closing: one person, one day.
CREATE TABLE cash.turn (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    drawer_id     uuid NOT NULL REFERENCES cash.drawer,
    office_id     uuid NOT NULL REFERENCES organisation.office,
    user_id       uuid NOT NULL,
    business_date date NOT NULL,
    state         text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'closed')),
    closed_at     timestamptz,
    closed_by     uuid,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((state = 'closed') = (closed_at IS NOT NULL)),
    CHECK ((closed_at IS NULL) = (closed_by IS NULL))
);
CREATE UNIQUE INDEX turn_one_drawer ON cash.turn (drawer_id) WHERE state = 'open';
CREATE UNIQUE INDEX turn_one_person ON cash.turn (user_id) WHERE state = 'open';
CREATE INDEX turn_office ON cash.turn (office_id, business_date);
CREATE INDEX turn_drawer ON cash.turn (drawer_id, id);
GRANT SELECT, INSERT (drawer_id, office_id, user_id, business_date, change_id), UPDATE (state, closed_at, closed_by) ON cash.turn TO binas_app;

CREATE FUNCTION cash.turn_stays() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'a closed drawer stays closed' USING ERRCODE = 'check_violation', CONSTRAINT = 'turn_closed';
END $$;
CREATE TRIGGER turn_stays BEFORE UPDATE ON cash.turn FOR EACH ROW WHEN (OLD.state = 'closed') EXECUTE FUNCTION cash.turn_stays();

-- The cash at a place: the vault of an office (the key of the office), or an
-- open drawer (the key of the turn). The program cannot write the amount.
CREATE TABLE cash.balance (
    place_id uuid NOT NULL,
    currency text NOT NULL REFERENCES organisation.currency,
    amount   platform.amount NOT NULL DEFAULT 0,
    held     platform.amount NOT NULL DEFAULT 0 CHECK (held >= 0), -- on its way to somebody
    lines    bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (place_id, currency),
    CONSTRAINT cash_enough CHECK (amount >= held)
) WITH (fillfactor = 80);
GRANT SELECT, INSERT (place_id, currency), UPDATE (held) ON cash.balance TO binas_app;

-- Everything that went in or out of a place.
CREATE TABLE cash.line (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    place_id      uuid NOT NULL,
    number        bigint NOT NULL, -- counts up in each place and currency
    turn_id       uuid REFERENCES cash.turn, -- nothing for the vault
    office_id     uuid NOT NULL REFERENCES organisation.office,
    business_date date NOT NULL,
    -- start: what the books had when the vault was used the first time.
    kind          text NOT NULL CHECK (kind IN ('start', 'vault', 'teller', 'bank', 'payment', 'difference')),
    currency      text NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount <> 0), -- above zero: in
    after         platform.amount NOT NULL,
    source        text NOT NULL CHECK (source ~ '^[a-z][a-z0-9_.]{1,60}$'),
    source_id     uuid,
    reference     text CHECK (length(reference) <= 60),
    user_id       uuid NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK (place_id = coalesce(turn_id, office_id))
) PARTITION BY RANGE (id);
CREATE INDEX line_place ON cash.line (place_id, currency, number);
CREATE INDEX line_turn ON cash.line (turn_id, id) WHERE turn_id IS NOT NULL;
CREATE INDEX line_office ON cash.line (office_id, currency, business_date, id);
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('cash.line', 'month', NULL, 3653);
GRANT SELECT, INSERT (place_id, turn_id, office_id, business_date, kind, currency, amount, source, source_id, reference, user_id, change_id) ON cash.line TO binas_app;

-- Moves the cash with each line. It works with the rights of the owner, so
-- nothing else needs the right to change an amount.
CREATE FUNCTION cash.move_cash() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NEW.turn_id IS NOT NULL THEN
        PERFORM FROM cash.turn WHERE id = NEW.turn_id AND state = 'open' AND office_id = NEW.office_id AND business_date = NEW.business_date FOR SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'this drawer is not open' USING ERRCODE = 'check_violation', CONSTRAINT = 'turn_closed';
        END IF;
    END IF;
    INSERT INTO cash.balance AS b (place_id, currency) VALUES (NEW.place_id, NEW.currency) ON CONFLICT DO NOTHING;
    UPDATE cash.balance SET amount = amount + NEW.amount, lines = lines + 1 WHERE place_id = NEW.place_id AND currency = NEW.currency
        RETURNING amount, lines INTO NEW.after, NEW.number;
    RETURN NEW;
END $$;
CREATE TRIGGER move_cash BEFORE INSERT ON cash.line FOR EACH ROW EXECUTE FUNCTION cash.move_cash();

-- Cash that goes from one place to another. Both people say yes: whoever
-- gives and whoever takes.
CREATE TABLE cash.move (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    kind          text NOT NULL CHECK (kind IN ('to_drawer', 'to_vault', 'to_teller', 'from_bank', 'to_bank')),
    office_id     uuid NOT NULL REFERENCES organisation.office,
    from_turn     uuid REFERENCES cash.turn,
    to_turn       uuid REFERENCES cash.turn,
    account_id    uuid REFERENCES ledger.account, -- of the bank
    business_date date NOT NULL,
    currency      text NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount > 0),
    notes         jsonb CHECK (jsonb_typeof(notes) = 'object'), -- what was counted: note, how many
    note          text CHECK (length(note) <= 300),
    slip          text CHECK (length(slip) <= 60),
    state         text NOT NULL CHECK (state IN ('on_the_way', 'done', 'refused')),
    reason        text CHECK (length(reason) <= 300), -- why it was refused
    made_by       uuid NOT NULL,
    ended_by      uuid,
    ended_at      timestamptz,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK (CASE kind WHEN 'to_drawer' THEN num_nonnulls(from_turn, account_id) = 0 AND to_turn IS NOT NULL
        WHEN 'to_vault' THEN num_nonnulls(to_turn, account_id) = 0 AND from_turn IS NOT NULL
        WHEN 'to_teller' THEN account_id IS NULL AND from_turn <> to_turn AND num_nonnulls(from_turn, to_turn) = 2
        ELSE account_id IS NOT NULL AND num_nonnulls(from_turn, to_turn) = 0 END),
    CHECK ((state = 'refused') = (reason IS NOT NULL)),
    CHECK ((state = 'on_the_way') = (ended_at IS NULL))
);
CREATE INDEX move_office ON cash.move (office_id, id);
CREATE INDEX move_from ON cash.move (from_turn, id) WHERE from_turn IS NOT NULL;
CREATE INDEX move_to ON cash.move (to_turn, id) WHERE to_turn IS NOT NULL;
CREATE INDEX move_open ON cash.move (office_id) WHERE state = 'on_the_way';
GRANT SELECT, INSERT, UPDATE (notes, state, reason, ended_by, ended_at) ON cash.move TO binas_app;
CREATE FUNCTION cash.move_stays() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'this cash is not on its way any more' USING ERRCODE = 'check_violation', CONSTRAINT = 'move_ended';
END $$;
CREATE TRIGGER move_stays BEFORE UPDATE ON cash.move FOR EACH ROW WHEN (OLD.state <> 'on_the_way') EXECUTE FUNCTION cash.move_stays();

-- What somebody counted, and what should have been there.
CREATE TABLE cash.count (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    place_id      uuid NOT NULL,
    turn_id       uuid REFERENCES cash.turn,
    office_id     uuid NOT NULL REFERENCES organisation.office,
    business_date date NOT NULL,
    currency      text NOT NULL,
    notes         jsonb NOT NULL CHECK (jsonb_typeof(notes) = 'object'),
    counted       platform.amount NOT NULL CHECK (counted >= 0),
    expected      platform.amount NOT NULL CHECK (expected >= 0),
    -- look: only to see. booked: what was missing or too much is in the books.
    kind          text NOT NULL CHECK (kind IN ('look', 'booked')),
    reason        text CHECK (length(reason) <= 300),
    user_id       uuid NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK (place_id = coalesce(turn_id, office_id)),
    CHECK (kind = 'look' OR counted = expected OR reason IS NOT NULL)
);
CREATE INDEX count_place ON cash.count (place_id, currency, id);
CREATE INDEX count_office ON cash.count (office_id, business_date, id);
CREATE INDEX count_wrong ON cash.count (office_id, business_date, id) WHERE kind = 'booked' AND counted <> expected;
GRANT SELECT, INSERT (place_id, turn_id, office_id, business_date, currency, notes, counted, expected, kind, reason, user_id, change_id) ON cash.count TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['line', 'count'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON cash.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
        EXECUTE format('CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON cash.%I FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;

SELECT platform.add_parts(120);
