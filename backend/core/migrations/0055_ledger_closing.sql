-- Piece 2I, first half: periods that are closed, sums that are frozen then,
-- the end of a year, and money that nobody could match yet. Again the database
-- itself keeps what may never go wrong:
--   * nothing is booked on a day that is closed for the office, or in a year
--     that is over;
--   * frozen sums are made here and nowhere else.

-- How an account counts in the cash flow statement.
ALTER TABLE ledger.account ADD COLUMN cash_flow text CHECK (cash_flow IN ('cash', 'operating', 'investing', 'financing'));
UPDATE ledger.account SET cash_flow = CASE WHEN kind = 'equity' THEN 'financing' ELSE 'operating' END;
UPDATE ledger.account SET cash_flow = 'cash' WHERE kind = 'asset' AND NOT header AND (tag IN ('Cash', 'Bank') OR id IN (
    SELECT account_id FROM ledger.mapping WHERE activity IN ('cash_at_vault', 'cash_with_tellers')));
ALTER TABLE ledger.account ALTER COLUMN cash_flow SET NOT NULL,
    ADD CONSTRAINT cash_is_asset CHECK (cash_flow <> 'cash' OR kind = 'asset');
GRANT INSERT (cash_flow), UPDATE (cash_flow) ON ledger.account TO binas_app;

-- The year end moves the result to the own capital. Its entries are a kind of
-- their own, so that an income statement can leave them out.
ALTER TABLE ledger.entry DROP CONSTRAINT entry_kind_check,
    ADD CONSTRAINT entry_kind_check CHECK (kind IN ('system', 'manual', 'opening', 'reversal', 'year_end'));
CREATE INDEX entry_opening ON ledger.entry (office_id) WHERE kind = 'opening';

ALTER TABLE ledger.day_total ADD COLUMN year_end boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT day_total_pkey, ADD PRIMARY KEY (business_date, office_id, account_id, currency, year_end);
CREATE INDEX day_total_year_end ON ledger.day_total (business_date) WHERE year_end;

CREATE OR REPLACE VIEW ledger.uncounted AS
    SELECT l.*, e.kind = 'year_end' AS year_end FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id
    WHERE e.transaction_id >= (SELECT until FROM ledger.counted);

CREATE OR REPLACE FUNCTION ledger.count_totals() RETURNS bigint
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
        SELECT l.business_date, l.office_id, l.account_id, l.currency, e.kind = 'year_end' AS year_end, sum(l.debit) AS debit, sum(l.credit) AS credit, count(*) AS n
        FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id
        WHERE e.transaction_id >= first AND e.transaction_id < until_now
        GROUP BY 1, 2, 3, 4, 5
    ), days AS (
        INSERT INTO ledger.day_total AS t (business_date, office_id, account_id, currency, year_end, debit, credit)
        SELECT business_date, office_id, account_id, currency, year_end, debit, credit FROM sums
        ON CONFLICT (business_date, office_id, account_id, currency, year_end) DO UPDATE SET debit = t.debit + excluded.debit, credit = t.credit + excluded.credit
    ), alls AS (
        INSERT INTO ledger.account_total AS t (account_id, office_id, currency, debit, credit)
        SELECT account_id, office_id, currency, sum(debit), sum(credit) FROM sums GROUP BY 1, 2, 3
        ON CONFLICT (account_id, office_id, currency) DO UPDATE SET debit = t.debit + excluded.debit, credit = t.credit + excluded.credit
    )
    SELECT coalesce(sum(n), 0) INTO done FROM sums;
    UPDATE ledger.counted SET until = until_now;
    RETURN done;
END $$;

-- Until which day the books of an office are closed. Empty: open again.
CREATE TABLE ledger.closed (
    office_id uuid PRIMARY KEY REFERENCES organisation.office,
    until     date,
    comment   text NOT NULL CHECK (length(comment) BETWEEN 1 AND 300),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
-- A year that is over. It stays closed for every office, also for new ones.
CREATE TABLE ledger.year (
    ends_on        date PRIMARY KEY,
    starts_on      date NOT NULL CHECK (starts_on < ends_on),
    account_id     uuid NOT NULL REFERENCES ledger.account,
    comment        text NOT NULL CHECK (length(comment) BETWEEN 1 AND 300),
    transaction_id xid8 NOT NULL DEFAULT pg_current_xact_id(),
    change_id      uuid NOT NULL REFERENCES platform.change
);
-- The sums from the first entry to the end of a closed day. A statement of
-- any later day adds only the days after it.
CREATE TABLE ledger.frozen_day (
    office_id uuid NOT NULL REFERENCES organisation.office,
    until     date NOT NULL,
    PRIMARY KEY (office_id, until)
);
CREATE TABLE ledger.frozen (
    office_id  uuid NOT NULL,
    until      date NOT NULL,
    currency   text NOT NULL,
    account_id uuid NOT NULL REFERENCES ledger.account,
    debit      numeric NOT NULL,
    credit     numeric NOT NULL,
    PRIMARY KEY (office_id, until, currency, account_id),
    CONSTRAINT frozen_day FOREIGN KEY (office_id, until) REFERENCES ledger.frozen_day ON DELETE CASCADE
);
GRANT SELECT ON ledger.closed, ledger.year, ledger.frozen_day, ledger.frozen TO binas_app;
GRANT INSERT (ends_on, starts_on, account_id, comment, change_id) ON ledger.year TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON ledger.year FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON ledger.year FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- A year ends for every account, also for one that is switched off by then.
DO $$ DECLARE
    old text := pg_get_functiondef('ledger.book()'::regprocedure);
    new text := replace(old, 'e.kind <> ''reversal''', 'e.kind NOT IN (''reversal'', ''year_end'')');
BEGIN
    IF new = old THEN
        RAISE EXCEPTION 'ledger.book() is not the function that was expected';
    END IF;
    EXECUTE new;
END $$;

-- Whoever books on an earlier day than today holds this lock with others;
-- closing holds it alone. So no entry slips into a period while it closes.
-- Payments of today never touch it: only days before today can be closed.
CREATE FUNCTION ledger.day_open() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    wrong record;
BEGIN
    IF NOT EXISTS (SELECT FROM (SELECT DISTINCT entry_id, business_date FROM new_line) l JOIN ledger.entry e ON e.id = l.entry_id
            JOIN platform.change c ON c.id = e.change_id WHERE l.business_date < c.business_date) THEN
        RETURN NULL;
    END IF;
    PERFORM pg_advisory_xact_lock_shared(7310032);
    SELECT l.office_id::text AS office INTO wrong FROM new_line l JOIN ledger.entry e ON e.id = l.entry_id LEFT JOIN ledger.closed c ON c.office_id = l.office_id
        WHERE CASE WHEN e.kind = 'year_end'
            THEN NOT EXISTS (SELECT FROM ledger.year y WHERE y.ends_on = l.business_date AND y.transaction_id = pg_current_xact_id())
            ELSE l.business_date <= c.until OR l.business_date <= (SELECT max(ends_on) FROM ledger.year) END
        LIMIT 1;
    IF FOUND THEN
        PERFORM ledger.refuse('period_closed', 'this day is closed', wrong.office);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER day_open AFTER INSERT ON ledger.line REFERENCING NEW TABLE AS new_line
    FOR EACH STATEMENT EXECUTE FUNCTION ledger.day_open();

-- What lies on the accounts at the end of a day. Without offices: all. It goes
-- the shorter way: forward from the last frozen sums, or back from the totals
-- of today. The plan is made anew each time, because one branch and all 800
-- need different ones.
CREATE FUNCTION ledger.sums(offices uuid[], in_currency text, at_end_of date)
RETURNS TABLE (office_id uuid, account_id uuid, currency text, debit numeric, credit numeric)
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp SET plan_cache_mode = force_custom_plan AS $$
#variable_conflict use_column
DECLARE
    known  uuid[];
    untils date[];
    floor  date;
BEGIN
    SELECT array_agg(x.office_id), array_agg(x.until), min(x.until) INTO known, untils, floor FROM (
        SELECT f.office_id, max(f.until) AS until FROM ledger.frozen_day f
        WHERE f.until <= at_end_of AND (offices IS NULL OR f.office_id = ANY(offices)) GROUP BY 1) x;
    known := coalesce(known, '{}');
    untils := coalesce(untils, '{}');
    IF floor IS NULL OR EXISTS (SELECT FROM ledger.account_total t WHERE (offices IS NULL OR t.office_id = ANY(offices)) AND t.office_id <> ALL(known)) THEN
        floor := (SELECT min(d.business_date) - 1 FROM ledger.day_total d);
    END IF;
    IF (SELECT max(d.business_date) FROM ledger.day_total d) - at_end_of < at_end_of - floor THEN
        RETURN QUERY SELECT x.office_id, x.account_id, x.currency, sum(x.debit), sum(x.credit) FROM (
            SELECT t.office_id, t.account_id, t.currency, t.debit, t.credit FROM ledger.account_total t
            UNION ALL
            SELECT d.office_id, d.account_id, d.currency, -d.debit, -d.credit FROM ledger.day_total d WHERE d.business_date > at_end_of
            UNION ALL
            SELECT u.office_id, u.account_id, u.currency, u.debit, u.credit FROM ledger.uncounted u WHERE u.business_date <= at_end_of
        ) x WHERE (in_currency IS NULL OR x.currency = in_currency) AND (offices IS NULL OR x.office_id = ANY(offices))
        GROUP BY 1, 2, 3 HAVING sum(x.debit) <> 0 OR sum(x.credit) <> 0;
        RETURN;
    END IF;
    RETURN QUERY SELECT x.office_id, x.account_id, x.currency, sum(x.debit), sum(x.credit) FROM (
        SELECT f.office_id, f.account_id, f.currency, f.debit, f.credit FROM unnest(known, untils) p (office, until) JOIN ledger.frozen f ON f.office_id = p.office AND f.until = p.until
        UNION ALL
        SELECT d.office_id, d.account_id, d.currency, d.debit, d.credit FROM ledger.day_total d LEFT JOIN unnest(known, untils) p (office, until) ON p.office = d.office_id
            WHERE d.business_date > floor AND d.business_date <= at_end_of AND (p.until IS NULL OR d.business_date > p.until)
        UNION ALL
        SELECT u.office_id, u.account_id, u.currency, u.debit, u.credit FROM ledger.uncounted u LEFT JOIN unnest(known, untils) p (office, until) ON p.office = u.office_id
            WHERE u.business_date <= at_end_of AND (p.until IS NULL OR u.business_date > p.until)
    ) x WHERE (in_currency IS NULL OR x.currency = in_currency) AND (offices IS NULL OR x.office_id = ANY(offices)) GROUP BY 1, 2, 3;
END $$;

-- What the year ends from a day to a day moved.
CREATE VIEW ledger.year_moved AS
    SELECT business_date, office_id, account_id, currency, debit, credit FROM ledger.day_total WHERE year_end
    UNION ALL SELECT business_date, office_id, account_id, currency, debit, credit FROM ledger.uncounted WHERE year_end;
GRANT SELECT ON ledger.year_moved TO binas_app;

-- Closes offices until a day, or opens them again after that day. Nothing:
-- everything open. The day is before the business date of the change.
CREATE FUNCTION ledger.close_until(offices uuid[], new_until date, why text, by_change uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(7310032);
    IF new_until >= (SELECT business_date FROM platform.change WHERE id = by_change) THEN
        PERFORM ledger.refuse('close_later', 'only days that are over can be closed');
    END IF;
    IF coalesce(new_until, '-infinity') < (SELECT max(ends_on) FROM ledger.year) THEN
        PERFORM ledger.refuse('year_closed', 'a year that is over stays closed');
    END IF;
    DELETE FROM ledger.frozen_day WHERE office_id = ANY(offices) AND until > coalesce(new_until, '-infinity');
    IF new_until IS NOT NULL THEN
        WITH needed AS MATERIALIZED (
            SELECT array_agg(o) AS list FROM unnest(offices) o WHERE NOT EXISTS (SELECT FROM ledger.frozen_day f WHERE f.office_id = o AND f.until = new_until)
        ), points AS (
            INSERT INTO ledger.frozen_day (office_id, until) SELECT o, new_until FROM needed, unnest(needed.list) o
        )
        INSERT INTO ledger.frozen (office_id, until, currency, account_id, debit, credit)
        SELECT s.office_id, new_until, s.currency, s.account_id, s.debit, s.credit FROM needed, ledger.sums(needed.list, NULL, new_until) s
        WHERE needed.list IS NOT NULL;
    END IF;
    INSERT INTO ledger.closed AS c (office_id, until, comment, version, change_id) SELECT o, new_until, why, 1, by_change FROM unnest(offices) o
        ON CONFLICT (office_id) DO UPDATE SET until = excluded.until, comment = excluded.comment, version = c.version + 1, change_id = excluded.change_id;
END $$;
REVOKE ALL ON FUNCTION ledger.close_until(uuid[], date, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ledger.close_until(uuid[], date, text, uuid) TO binas_app;

-- A year ends once every office with entries is closed until its last day, and
-- one year after the other.
CREATE FUNCTION ledger.year_ends() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(7310032);
    IF NEW.starts_on <> (SELECT max(ends_on) + 1 FROM ledger.year) THEN
        PERFORM ledger.refuse('year_order', 'one year follows the other');
    END IF;
    IF EXISTS (SELECT FROM (SELECT DISTINCT office_id FROM ledger.account_total UNION SELECT office_id FROM ledger.uncounted) o
            LEFT JOIN ledger.closed c ON c.office_id = o.office_id WHERE c.until IS NULL OR c.until < NEW.ends_on) THEN
        PERFORM ledger.refuse('year_open', 'an office is not closed until the end of the year');
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER year_ends BEFORE INSERT ON ledger.year FOR EACH ROW EXECUTE FUNCTION ledger.year_ends();

-- Adds the entries of the year end, booked just now, to the sums that were
-- frozen before.
CREATE FUNCTION ledger.freeze_year(ended date) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    INSERT INTO ledger.frozen AS f (office_id, until, currency, account_id, debit, credit)
    SELECT l.office_id, d.until, l.currency, l.account_id, sum(l.debit), sum(l.credit)
    FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id JOIN ledger.frozen_day d ON d.office_id = l.office_id AND d.until >= ended
        JOIN ledger.year y ON y.ends_on = ended AND y.transaction_id = pg_current_xact_id()
    WHERE e.transaction_id = pg_current_xact_id() AND e.kind = 'year_end' AND e.business_date = ended
    GROUP BY 1, 2, 3, 4
    ON CONFLICT (office_id, until, currency, account_id) DO UPDATE SET debit = f.debit + excluded.debit, credit = f.credit + excluded.credit
$$;
REVOKE ALL ON FUNCTION ledger.freeze_year(date) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ledger.freeze_year(date) TO binas_app;

-- Money that nobody could match yet. Each one has an owner and a last day.
CREATE TABLE ledger.suspense (
    id              uuid PRIMARY KEY,
    office_id       uuid NOT NULL REFERENCES organisation.office,
    currency        text NOT NULL REFERENCES organisation.currency,
    -- in: we have money and do not know whose. out: money is gone and nobody knows for what.
    direction       text NOT NULL CHECK (direction IN ('in', 'out')),
    amount          platform.amount NOT NULL CHECK (amount > 0),
    account_id      uuid NOT NULL REFERENCES ledger.account,
    from_account_id uuid NOT NULL REFERENCES ledger.account,
    received_on     date NOT NULL,
    reference       text CHECK (length(reference) <= 60),
    known           text NOT NULL CHECK (length(known) BETWEEN 1 AND 300),
    owner_id        uuid NOT NULL REFERENCES organisation.employee,
    due_on          date NOT NULL,
    entry_id        uuid NOT NULL REFERENCES ledger.entry,
    solution        text CHECK (length(solution) BETWEEN 1 AND 300),
    solved_on       date,
    solved_entry_id uuid REFERENCES ledger.entry,
    version         integer NOT NULL CHECK (version > 0),
    change_id       uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT suspense_solved CHECK (num_nonnulls(solution, solved_on, solved_entry_id) IN (0, 3))
);
CREATE INDEX suspense_open ON ledger.suspense (due_on, id) WHERE solved_on IS NULL;
CREATE INDEX suspense_solved ON ledger.suspense (solved_on DESC, id DESC) WHERE solved_on IS NOT NULL;
CREATE INDEX suspense_account ON ledger.suspense (account_id) WHERE solved_on IS NULL;
GRANT SELECT, INSERT, UPDATE (owner_id, due_on, known, solution, solved_on, solved_entry_id, version, change_id) ON ledger.suspense TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON ledger.suspense FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What opening balances put on the account between offices, less those that were
-- reversed. While the old books come in one office after the other, it is not
-- zero; everything else must be.
CREATE FUNCTION ledger.opened_between(account uuid, in_currency text) RETURNS numeric
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT coalesce(sum(l.debit - l.credit), 0) FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id
    WHERE e.kind = 'opening' AND l.account_id = account AND l.currency = in_currency AND NOT EXISTS (SELECT FROM ledger.reversal r WHERE r.entry_id = e.id)
$$;

-- Reports can leave out what the end of a year moved.
CREATE OR REPLACE VIEW report.ledger_days WITH (security_barrier) AS
SELECT t.business_date, t.office_id, t.account_id, a.code, a.name AS account, a.kind, t.currency, t.debit::numeric AS debit, t.credit::numeric AS credit, t.year_end
FROM (SELECT business_date, office_id, account_id, currency, debit, credit, year_end FROM ledger.day_total
    UNION ALL SELECT business_date, office_id, account_id, currency, debit, credit, year_end FROM ledger.uncounted) t JOIN ledger.account a ON a.id = t.account_id
WHERE (SELECT report.everywhere()) OR t.office_id IN (SELECT report.offices());
