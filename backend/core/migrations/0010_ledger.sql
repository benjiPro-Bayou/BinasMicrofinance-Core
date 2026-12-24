-- Piece 1I: the ledger. What may never go wrong is kept here, by the database
-- itself, and not only by the program:
--   * in every entry debit equals credit, for each office and each currency;
--   * a booked entry is never changed and never gets another line;
--   * the balance of a client account moves only with a line, in the same
--     transaction, and never below its limit.

CREATE SCHEMA ledger;
GRANT USAGE ON SCHEMA ledger TO binas_app;

CREATE TABLE ledger.account (
    id            uuid PRIMARY KEY,
    code          text NOT NULL CONSTRAINT account_code UNIQUE CHECK (code ~ '^[0-9A-Z][0-9A-Z.-]{0,19}$'),
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    kind          text NOT NULL CHECK (kind IN ('asset', 'liability', 'equity', 'income', 'expense')),
    -- A header only groups others. Nothing is booked on it.
    header        boolean NOT NULL,
    parent_id     uuid CHECK (parent_id <> id),
    parent_header boolean NOT NULL GENERATED ALWAYS AS (true) STORED,
    tag           text CHECK (length(tag) BETWEEN 1 AND 40),
    -- What people may book by hand: both sides, one of them, or nothing.
    manual        text NOT NULL CHECK (manual IN ('both', 'debit', 'credit', 'none')),
    description   text NOT NULL CHECK (length(description) <= 300),
    status        text NOT NULL CHECK (status IN ('active', 'disabled')),
    version       integer NOT NULL CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT header_not_manual CHECK (NOT header OR manual = 'none'),
    CONSTRAINT account_group UNIQUE (id, kind, header),
    CONSTRAINT account_parent FOREIGN KEY (parent_id, kind, parent_header) REFERENCES ledger.account (id, kind, header)
);
CREATE INDEX account_below ON ledger.account (parent_id);
GRANT SELECT, INSERT (id, code, name, kind, header, parent_id, tag, manual, description, status, version, change_id), DELETE ON ledger.account TO binas_app;
GRANT UPDATE (code, name, kind, header, parent_id, tag, manual, description, status, version, change_id) ON ledger.account TO binas_app;

-- Which account the system uses for what happens, such as "cash with tellers".
CREATE TABLE ledger.mapping (
    activity   text PRIMARY KEY CHECK (activity ~ '^[a-z][a-z_]{1,40}$'),
    account_id uuid NOT NULL CONSTRAINT mapping_account REFERENCES ledger.account,
    version    integer NOT NULL CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX mapping_by_account ON ledger.mapping (account_id);
GRANT SELECT, INSERT, UPDATE ON ledger.mapping TO binas_app;

-- A posting that comes again and again, with the accounts chosen before.
CREATE TABLE ledger.rule (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CONSTRAINT rule_name UNIQUE CHECK (length(name) BETWEEN 1 AND 80),
    office_id   uuid REFERENCES organisation.office,
    description text NOT NULL CHECK (length(description) <= 300),
    debit_tag   text,
    debit_many  boolean NOT NULL,
    credit_tag  text,
    credit_many boolean NOT NULL,
    status      text NOT NULL CHECK (status IN ('active', 'disabled')),
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE ON ledger.rule TO binas_app;
CREATE TABLE ledger.rule_account (
    rule_id    uuid NOT NULL REFERENCES ledger.rule,
    side       text NOT NULL CHECK (side IN ('debit', 'credit')),
    account_id uuid NOT NULL CONSTRAINT rule_account_known REFERENCES ledger.account,
    PRIMARY KEY (rule_id, side, account_id)
);
CREATE INDEX rule_account_by_account ON ledger.rule_account (account_id);
GRANT SELECT, INSERT, DELETE ON ledger.rule_account TO binas_app;

-- One row for each posting. The key starts with the time, so the tables grow
-- at their end and old months stay as they are.
CREATE TABLE ledger.entry (
    id             uuid PRIMARY KEY DEFAULT uuidv7(),
    transaction_id xid8 NOT NULL DEFAULT pg_current_xact_id(),
    number         bigint GENERATED ALWAYS AS IDENTITY,
    change_id      uuid NOT NULL REFERENCES platform.change,
    kind           text NOT NULL CHECK (kind IN ('system', 'manual', 'opening', 'reversal')),
    source         text NOT NULL CHECK (source ~ '^[a-z][a-z0-9_.]{1,60}$'), -- what happened, such as "loan.repayment"
    source_id      uuid,                                                     -- the record it belongs to
    business_date  date NOT NULL,
    office_id      uuid NOT NULL REFERENCES organisation.office,
    rule_id        uuid REFERENCES ledger.rule,
    reference      text CHECK (length(reference) <= 60),
    comment        text CHECK (length(comment) <= 300),
    payment        jsonb CHECK (jsonb_typeof(payment) = 'object'),
    -- The key says in which month the entry lies. A business date far after it
    -- would make people look in the wrong place.
    CONSTRAINT entry_date CHECK (business_date <= (uuid_extract_timestamp(id) AT TIME ZONE 'UTC')::date + 7)
) PARTITION BY RANGE (id);
CREATE INDEX entry_order ON ledger.entry (transaction_id);
CREATE INDEX entry_number ON ledger.entry (number);
CREATE INDEX entry_day ON ledger.entry (business_date, id);
CREATE INDEX entry_office ON ledger.entry (office_id, business_date, id);
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('ledger.entry', 'month', NULL, 3653);
GRANT SELECT, INSERT (change_id, kind, source, source_id, business_date, office_id, rule_id, reference, comment, payment) ON ledger.entry TO binas_app;

-- An entry is undone once, by another one.
CREATE TABLE ledger.reversal (
    entry_id    uuid CONSTRAINT reversed_once PRIMARY KEY REFERENCES ledger.entry,
    reversed_by uuid NOT NULL UNIQUE REFERENCES ledger.entry CHECK (reversed_by <> entry_id)
);
GRANT SELECT, INSERT ON ledger.reversal TO binas_app;

-- The balance of each client account, small and always right. The columns that
-- follow from the lines cannot be written by the program.
CREATE TABLE ledger.customer_account (
    id             uuid PRIMARY KEY,
    account_id     uuid NOT NULL REFERENCES ledger.account,
    office_id      uuid NOT NULL REFERENCES organisation.office,
    currency       text NOT NULL REFERENCES organisation.currency,
    -- Savings grow with a credit, loans with a debit.
    credit_side    boolean NOT NULL,
    -- Many payments a second go to a busy account, such as a shop with
    -- thousands of clients. Money for it waits as a line of its own and is
    -- added every few seconds, so the payments do not wait for each other.
    busy           boolean NOT NULL DEFAULT false,
    least          platform.amount DEFAULT 0, -- empty: no limit
    held           platform.amount NOT NULL DEFAULT 0 CHECK (held >= 0),
    status         text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    balance        platform.amount NOT NULL DEFAULT 0,
    business_date  date NOT NULL,
    previous_close platform.amount NOT NULL DEFAULT 0, -- at the end of the day before business_date
    CONSTRAINT balance_enough CHECK (balance - held >= least)
) WITH (fillfactor = 80);
GRANT SELECT, INSERT (id, account_id, office_id, currency, credit_side, busy, least, business_date),
    UPDATE (busy, least, held, status) ON ledger.customer_account TO binas_app;

CREATE TABLE ledger.busy_amount (
    customer_id   uuid NOT NULL REFERENCES ledger.customer_account,
    entry_id      uuid NOT NULL,
    business_date date NOT NULL,
    amount        platform.amount NOT NULL
);
CREATE INDEX busy_amount_of ON ledger.busy_amount (customer_id);
GRANT SELECT ON ledger.busy_amount TO binas_app;

CREATE TABLE ledger.line (
    entry_id      uuid NOT NULL REFERENCES ledger.entry,
    number        smallint NOT NULL CHECK (number > 0),
    business_date date NOT NULL,
    office_id     uuid NOT NULL,
    account_id    uuid NOT NULL CONSTRAINT line_account REFERENCES ledger.account,
    customer_id   uuid,
    currency      text NOT NULL REFERENCES organisation.currency,
    debit         platform.amount NOT NULL,
    credit        platform.amount NOT NULL,
    CONSTRAINT line_one_side CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0)),
    PRIMARY KEY (entry_id, number)
) PARTITION BY RANGE (entry_id);
CREATE INDEX line_of_account ON ledger.line (account_id, business_date, entry_id);
CREATE INDEX line_of_customer ON ledger.line (customer_id, business_date, entry_id) WHERE customer_id IS NOT NULL;
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('ledger.line', 'month', NULL, 3653);
GRANT SELECT, INSERT ON ledger.line TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['entry', 'line', 'reversal'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON ledger.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
        EXECUTE format('CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON ledger.%I FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;

CREATE FUNCTION ledger.refuse(rule text, message text, about text DEFAULT '') RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '%', message USING ERRCODE = 'check_violation', CONSTRAINT = rule, DETAIL = about;
END $$;

-- Adds what waits for a busy account to its balance.
CREATE FUNCTION ledger.add_busy(customer uuid) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    done integer;
BEGIN
    PERFORM FROM ledger.customer_account WHERE id = customer FOR UPDATE;
    WITH gone AS (
        DELETE FROM ledger.busy_amount WHERE customer_id = customer RETURNING business_date, amount
    ), latest AS (
        SELECT count(*)::integer AS n, sum(amount) AS total, max(business_date) AS last_day FROM gone
    )
    UPDATE ledger.customer_account c SET
        balance = c.balance + l.total,
        previous_close = CASE WHEN l.last_day > c.business_date
            THEN c.balance + coalesce((SELECT sum(g.amount) FROM gone g WHERE g.business_date < l.last_day), 0)
            ELSE c.previous_close + coalesce((SELECT sum(g.amount) FROM gone g WHERE g.business_date < c.business_date), 0) END,
        business_date = greatest(c.business_date, l.last_day)
    FROM latest l WHERE c.id = customer AND l.n > 0 RETURNING l.n INTO done;
    RETURN coalesce(done, 0);
END $$;
REVOKE ALL ON FUNCTION ledger.add_busy(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ledger.add_busy(uuid) TO binas_app;

-- Runs once for all lines of a statement. It works with the rights of the
-- owner, so nothing else needs the right to change a balance.
CREATE FUNCTION ledger.book() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    wrong record;
    customer record;
BEGIN
    SELECT l.entry_id, l.currency INTO wrong FROM new_line l
        GROUP BY l.entry_id, l.office_id, l.currency HAVING sum(l.debit) <> sum(l.credit) LIMIT 1;
    IF FOUND THEN
        PERFORM ledger.refuse('entry_balanced', 'debit and credit are not equal', wrong.currency);
    END IF;

    SELECT CASE
            WHEN e.transaction_id <> pg_current_xact_id() THEN 'entry_closed'
            WHEN e.business_date <> l.business_date THEN 'line_date'
            WHEN a.header THEN 'account_header'
            WHEN a.status <> 'active' AND e.kind <> 'reversal' THEN 'account_disabled'
            WHEN e.kind = 'manual' AND l.customer_id IS NOT NULL THEN 'account_not_manual'
            ELSE 'account_not_manual' END AS rule, a.id::text AS account
        INTO wrong
        FROM new_line l JOIN ledger.entry e ON e.id = l.entry_id JOIN ledger.account a ON a.id = l.account_id
        WHERE e.transaction_id <> pg_current_xact_id() OR e.business_date <> l.business_date OR a.header
            OR a.status <> 'active' AND e.kind <> 'reversal'
            OR e.kind = 'manual' AND (l.customer_id IS NOT NULL OR a.manual = 'none' OR a.manual = 'debit' AND l.credit > 0 OR a.manual = 'credit' AND l.debit > 0)
        LIMIT 1;
    IF FOUND THEN
        PERFORM ledger.refuse(wrong.rule, 'this account or entry does not take the line', wrong.account);
    END IF;

    IF NOT EXISTS (SELECT FROM new_line WHERE customer_id IS NOT NULL) THEN
        RETURN NULL;
    END IF;
    -- Always in the order of the key, so that two payments between the same
    -- accounts never wait for each other in a circle.
    FOR customer IN
        SELECT c.id, bool_or(l.debit > 0 AND c.credit_side OR l.credit > 0 AND NOT c.credit_side) AS takes
            FROM ledger.customer_account c JOIN new_line l ON l.customer_id = c.id WHERE c.busy GROUP BY c.id ORDER BY c.id
    LOOP
        IF customer.takes THEN
            PERFORM ledger.add_busy(customer.id);
        END IF;
    END LOOP;
    PERFORM FROM ledger.customer_account c
        WHERE NOT c.busy AND c.id IN (SELECT l.customer_id FROM new_line l) ORDER BY c.id FOR UPDATE;

    SELECT l.customer_id::text AS id INTO wrong FROM new_line l LEFT JOIN ledger.customer_account c ON c.id = l.customer_id
        WHERE l.customer_id IS NOT NULL AND (c.id IS NULL OR c.status <> 'open' OR c.account_id <> l.account_id OR c.office_id <> l.office_id OR c.currency <> l.currency)
        LIMIT 1;
    IF FOUND THEN
        PERFORM ledger.refuse('customer_fits', 'this client account does not take the line', wrong.id);
    END IF;

    INSERT INTO ledger.busy_amount (customer_id, entry_id, business_date, amount)
        SELECT c.id, l.entry_id, l.business_date, CASE WHEN c.credit_side THEN l.credit ELSE l.debit END
        FROM new_line l JOIN ledger.customer_account c ON c.id = l.customer_id
        WHERE c.busy AND (CASE WHEN c.credit_side THEN l.credit ELSE l.debit END) > 0;

    WITH moved AS (
        SELECT c.id, max(l.business_date) AS last_day,
            sum(CASE WHEN c.credit_side THEN l.credit - l.debit ELSE l.debit - l.credit END) AS total
        FROM new_line l JOIN ledger.customer_account c ON c.id = l.customer_id
        WHERE NOT c.busy OR (CASE WHEN c.credit_side THEN l.debit ELSE l.credit END) > 0
        GROUP BY c.id
    )
    UPDATE ledger.customer_account c SET
        balance = c.balance + m.total,
        previous_close = CASE WHEN m.last_day > c.business_date THEN c.balance ELSE c.previous_close END
            + coalesce((SELECT sum(CASE WHEN c.credit_side THEN l.credit - l.debit ELSE l.debit - l.credit END) FROM new_line l
                WHERE l.customer_id = c.id AND l.business_date < greatest(c.business_date, m.last_day)), 0),
        business_date = greatest(c.business_date, m.last_day)
    FROM moved m WHERE c.id = m.id;
    RETURN NULL;
END $$;
CREATE TRIGGER book AFTER INSERT ON ledger.line REFERENCING NEW TABLE AS new_line
    FOR EACH STATEMENT EXECUTE FUNCTION ledger.book();

-- What cannot change once something is booked. Another kind would move old
-- figures to another place in the balance sheet.
CREATE FUNCTION ledger.account_stays() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF (NEW.kind, NEW.header) IS DISTINCT FROM (OLD.kind, OLD.header) AND EXISTS (SELECT FROM ledger.line WHERE account_id = OLD.id) THEN
        PERFORM ledger.refuse('account_in_use', 'the kind and use of an account with entries stay');
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER account_stays BEFORE UPDATE ON ledger.account FOR EACH ROW EXECUTE FUNCTION ledger.account_stays();

-- Totals of each day and all together, for reports and for the balance of an
-- account. They are counted in the background, a little behind; who reads
-- adds what is not counted yet (ledger.uncounted).
CREATE TABLE ledger.day_total (
    business_date date NOT NULL,
    office_id     uuid NOT NULL,
    account_id    uuid NOT NULL REFERENCES ledger.account,
    currency      text NOT NULL,
    debit         numeric NOT NULL,
    credit        numeric NOT NULL,
    PRIMARY KEY (business_date, office_id, account_id, currency)
);
CREATE TABLE ledger.account_total (
    account_id uuid NOT NULL REFERENCES ledger.account,
    office_id  uuid NOT NULL,
    currency   text NOT NULL,
    debit      numeric NOT NULL,
    credit     numeric NOT NULL,
    PRIMARY KEY (account_id, office_id, currency)
) WITH (fillfactor = 80);
CREATE TABLE ledger.counted (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    until    xid8 NOT NULL -- not included
);
INSERT INTO ledger.counted (until) VALUES ('0');
GRANT SELECT ON ledger.day_total, ledger.account_total, ledger.counted TO binas_app;

CREATE VIEW ledger.uncounted AS
    SELECT l.* FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id
    WHERE e.transaction_id >= (SELECT until FROM ledger.counted);
GRANT SELECT ON ledger.uncounted TO binas_app;

-- Counts every entry whose transaction, and every one before it, has ended.
-- Gives the number of lines.
CREATE FUNCTION ledger.count_totals() RETURNS bigint
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    first xid8;
    until_now xid8;
    done bigint;
BEGIN
    SELECT until INTO first FROM ledger.counted FOR UPDATE;
    until_now := pg_snapshot_xmin(pg_current_snapshot());
    IF until_now <= first THEN
        RETURN 0;
    END IF;
    WITH sums AS MATERIALIZED (
        SELECT l.business_date, l.office_id, l.account_id, l.currency, sum(l.debit) AS debit, sum(l.credit) AS credit, count(*) AS n
        FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id
        WHERE e.transaction_id >= first AND e.transaction_id < until_now
        GROUP BY 1, 2, 3, 4
    ), days AS (
        INSERT INTO ledger.day_total AS t (business_date, office_id, account_id, currency, debit, credit)
        SELECT business_date, office_id, account_id, currency, debit, credit FROM sums
        ON CONFLICT (business_date, office_id, account_id, currency) DO UPDATE SET debit = t.debit + excluded.debit, credit = t.credit + excluded.credit
    ), alls AS (
        INSERT INTO ledger.account_total AS t (account_id, office_id, currency, debit, credit)
        SELECT account_id, office_id, currency, sum(debit), sum(credit) FROM sums GROUP BY 1, 2, 3
        ON CONFLICT (account_id, office_id, currency) DO UPDATE SET debit = t.debit + excluded.debit, credit = t.credit + excluded.credit
    )
    SELECT coalesce(sum(n), 0) INTO done FROM sums;
    UPDATE ledger.counted SET until = until_now;
    RETURN done;
END $$;
REVOKE ALL ON FUNCTION ledger.count_totals() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ledger.count_totals() TO binas_app;

SELECT platform.add_parts(120);
