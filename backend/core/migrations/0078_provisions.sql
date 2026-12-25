-- Piece 2I: provisions for loans. At the end of a month the day end writes down
-- how every loan stands and works out both ways: by late days, as the authority
-- says, and the expected loss in three stages. One of them is booked.

CREATE SCHEMA provisions;
GRANT USAGE ON SCHEMA provisions TO binas_app;

CREATE TABLE provisions.setting (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    way       text NOT NULL CHECK (way IN ('regulator', 'own')),
    take_back boolean NOT NULL,
    calendar  text NOT NULL CHECK (calendar IN ('gregorian', 'ethiopian')),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (way, take_back, calendar, version, change_id) ON provisions.setting TO binas_app;

CREATE TABLE provisions.month (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    ends_on    date NOT NULL UNIQUE,
    state      text NOT NULL DEFAULT 'working' CHECK (state IN ('working', 'ready', 'booked')),
    again      boolean NOT NULL DEFAULT false, -- somebody asked to work it out again
    way        text CHECK (way IN ('regulator', 'own')),
    taken_back boolean,
    booked_on  date,
    version    integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((state = 'booked') = (way IS NOT NULL) AND (state = 'booked') = (booked_on IS NOT NULL) AND (state = 'booked') = (taken_back IS NOT NULL)),
    CHECK (NOT again OR state = 'working')
);
CREATE UNIQUE INDEX month_again ON provisions.month (again) WHERE again;
GRANT SELECT, INSERT (ends_on, change_id), UPDATE (state, again, way, taken_back, booked_on, version, change_id) ON provisions.month TO binas_app;

-- What is booked stays as it is, also for the database.
CREATE FUNCTION provisions.keep_booked() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF (SELECT m.state FROM provisions.month m WHERE m.id = OLD.month_id) = 'booked' THEN
        RAISE EXCEPTION 'the provisions of this month are booked' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
END $$;

-- One loan at the end of a month: how it stood, and what was worked out of it.
CREATE TABLE provisions.loan (
    month_id     uuid NOT NULL REFERENCES provisions.month,
    loan_id      uuid NOT NULL,
    number       text NOT NULL,
    office_id    uuid NOT NULL,
    product_id   uuid NOT NULL,
    currency     text NOT NULL,
    principal    platform.amount NOT NULL CHECK (principal >= 0),
    carried      platform.amount NOT NULL CHECK (carried >= 0), -- with interest and fees that are in the books
    owed         numeric[] NOT NULL CHECK (cardinality(owed) > 0), -- carried, then what is left after each year
    security     platform.amount NOT NULL CHECK (security >= 0),
    late_days    integer NOT NULL CHECK (late_days >= 0),
    changed_on   date,            -- of the last new terms
    lost         boolean NOT NULL, -- charged off
    rate         numeric NOT NULL,

    r_group      text NOT NULL,   -- by late days; empty without a rule
    r_from       integer,
    r_to         integer,
    r_rate       numeric,
    r_amount     platform.amount NOT NULL CHECK (r_amount >= 0),
    r_account    uuid,
    r_expense    uuid,

    o_group      text NOT NULL,   -- the stage
    o_amount     platform.amount NOT NULL CHECK (o_amount >= 0),
    o_account    uuid,
    o_expense    uuid,
    PRIMARY KEY (month_id, loan_id),
    CHECK ((r_group = '') = (r_account IS NULL) AND (r_group = '') = (r_expense IS NULL)),
    CHECK ((o_group = '') = (o_account IS NULL) AND (o_group = '') = (o_expense IS NULL))
);
CREATE INDEX loan_late ON provisions.loan (month_id, r_group, loan_id);
CREATE INDEX loan_stage ON provisions.loan (month_id, o_group, loan_id);
CREATE INDEX loan_office ON provisions.loan (month_id, office_id, loan_id);
GRANT SELECT, INSERT, UPDATE (r_group, r_from, r_to, r_rate, r_amount, r_account, r_expense, o_group, o_amount, o_account, o_expense) ON provisions.loan TO binas_app;
CREATE TRIGGER keep_booked BEFORE UPDATE OR DELETE ON provisions.loan FOR EACH ROW EXECUTE FUNCTION provisions.keep_booked();

-- The sums of an office, so that no page adds up a million loans.
CREATE TABLE provisions.sum (
    month_id   uuid NOT NULL REFERENCES provisions.month,
    way        text NOT NULL CHECK (way IN ('regulator', 'own')),
    office_id  uuid NOT NULL,
    currency   text NOT NULL,
    grp        text NOT NULL,
    from_days  integer,
    to_days    integer,
    rate       numeric,
    account_id uuid,
    expense_id uuid,
    loans      bigint NOT NULL,
    balance    platform.amount NOT NULL,
    security   platform.amount NOT NULL,
    amount     platform.amount NOT NULL
);
CREATE INDEX sum_month ON provisions.sum (month_id, currency);
GRANT SELECT, INSERT, DELETE ON provisions.sum TO binas_app;
CREATE TRIGGER keep_booked BEFORE UPDATE OR DELETE ON provisions.sum FOR EACH ROW EXECUTE FUNCTION provisions.keep_booked();

-- What lies in the books after a month, and with which entries it came there.
CREATE TABLE provisions.booked (
    month_id   uuid NOT NULL REFERENCES provisions.month,
    office_id  uuid NOT NULL,
    currency   text NOT NULL,
    account_id uuid NOT NULL,
    expense_id uuid NOT NULL,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    PRIMARY KEY (month_id, office_id, currency, account_id, expense_id)
);
CREATE TABLE provisions.entry (
    month_id  uuid NOT NULL REFERENCES provisions.month,
    office_id uuid NOT NULL,
    entry_id  uuid NOT NULL,
    number    bigint NOT NULL,
    back_id   uuid, -- takes it back on the next day
    PRIMARY KEY (month_id, office_id)
);
GRANT SELECT, INSERT ON provisions.booked, provisions.entry TO binas_app;
DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['booked', 'entry'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON provisions.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
    EXECUTE 'CREATE TRIGGER refuse_delete BEFORE DELETE ON provisions.month FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()';
END $$;

-- What reports may read. Every loan with both ways, at the end of each month.
CREATE VIEW report.provisions_loans WITH (security_barrier) AS
SELECT m.ends_on, m.state, m.way AS booked_way, l.loan_id, l.number, l.office_id, l.product_id, l.currency, l.principal::numeric AS principal, l.carried::numeric AS carried, l.security::numeric AS security, l.late_days, l.changed_on, l.lost,
    nullif(l.r_group, '') AS category, l.r_from AS category_from, l.r_rate AS category_rate, l.r_amount::numeric AS by_days, nullif(l.o_group, '') AS stage, l.o_amount::numeric AS expected_loss
FROM provisions.loan l JOIN provisions.month m ON m.id = l.month_id
WHERE m.state <> 'working' AND ((SELECT report.everywhere()) OR l.office_id = ANY (ARRAY(SELECT report.offices())));

CREATE VIEW report.provisions_sums WITH (security_barrier) AS
SELECT m.ends_on, m.state, m.way AS booked_way, s.way, s.office_id, s.currency, nullif(s.grp, '') AS category, s.from_days, s.to_days, s.rate, s.loans, s.balance::numeric AS balance, s.security::numeric AS security, s.amount::numeric AS amount
FROM provisions.sum s JOIN provisions.month m ON m.id = s.month_id
WHERE m.state <> 'working' AND ((SELECT report.everywhere()) OR s.office_id = ANY (ARRAY(SELECT report.offices())));
GRANT SELECT ON report.provisions_loans, report.provisions_sums TO binas_report;
