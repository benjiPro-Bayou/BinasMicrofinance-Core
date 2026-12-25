-- Piece 2E, the second half: loans that were paid out. The ledger keeps the
-- principal. Everything else follows from the contract and from what happened.

-- An application is over when all its loans are paid out.
ALTER TABLE loans.application DROP CONSTRAINT application_stage_check;
ALTER TABLE loans.application ADD CONSTRAINT application_stage_check
    CHECK (stage IN ('contact', 'documents', 'checks', 'offer', 'ready', 'rejected', 'withdrawn', 'paid'));
ALTER TABLE loans.application ADD CONSTRAINT application_paid CHECK (stage <> 'paid' OR approved_on IS NOT NULL);

CREATE TABLE loans.account (
    id             uuid PRIMARY KEY,     -- also that of the client account in the ledger
    number         text NOT NULL,
    application_id uuid REFERENCES loans.application,
    client_id      uuid NOT NULL,
    group_id       uuid,                 -- the group that stands for it
    office_id      uuid NOT NULL REFERENCES organisation.office,
    officer_id     uuid NOT NULL,
    product_id     uuid NOT NULL,
    currency       text NOT NULL,
    control_id     uuid NOT NULL REFERENCES ledger.account,
    money_id       uuid,                 -- the savings account that got the money and pays
    amount         platform.amount NOT NULL CHECK (amount > 0),
    contract       jsonb NOT NULL,       -- never changes; what changes is an event
    terms_from     jsonb NOT NULL,
    books          jsonb NOT NULL,       -- the accounts of the ledger that this loan goes to
    booked         jsonb NOT NULL,       -- what is booked of it on each of them
    start_fees     jsonb NOT NULL,
    status         text NOT NULL CHECK (status IN ('active', 'closed', 'cancelled', 'written_off')),
    paid_on        date NOT NULL,
    closed_on      date,
    reason         text,
    purpose        text,
    sector         text,
    employer       text,
    insider        boolean NOT NULL,
    counts         boolean NOT NULL,     -- for the next loan of the client
    well_paid      boolean,              -- known when it is paid back
    -- How it stands in the morning of a day. Lists and limits read it.
    through        date NOT NULL,
    principal      platform.amount NOT NULL CHECK (principal >= 0),
    to_come        platform.amount NOT NULL CHECK (to_come >= 0),
    owed           platform.amount NOT NULL CHECK (owed >= 0),   -- due and not paid
    past           platform.amount NOT NULL CHECK (past >= 0),   -- of it, from days before
    costs_owed     platform.amount NOT NULL CHECK (costs_owed >= 0), -- of what is due, all but principal
    accrued        platform.amount NOT NULL,
    held           platform.amount NOT NULL CHECK (held >= 0),
    next_on        date,
    next_amount    platform.amount,
    last_on        date,
    late_days      integer NOT NULL,
    group_days     integer NOT NULL,
    late_most      integer NOT NULL,
    monthly        platform.amount NOT NULL,
    version        integer NOT NULL,
    change_id      uuid NOT NULL REFERENCES platform.change,
    CHECK ((status IN ('closed', 'cancelled')) = (closed_on IS NOT NULL))
) WITH (fillfactor = 80);
CREATE UNIQUE INDEX account_part ON loans.account (application_id, client_id);
CREATE INDEX account_night ON loans.account (office_id, id) WHERE status = 'active';
CREATE INDEX account_office ON loans.account (office_id, id);
CREATE INDEX account_late ON loans.account (office_id, id) WHERE status = 'active' AND past > 0;
CREATE INDEX account_client ON loans.account (client_id, id);
CREATE INDEX account_group ON loans.account (group_id, id) WHERE group_id IS NOT NULL;
CREATE INDEX account_officer ON loans.account (officer_id, id);
CREATE INDEX account_product ON loans.account (product_id, id);

-- Parts of a loan that is not paid out at once.
CREATE TABLE loans.tranche (
    loan_id    uuid NOT NULL REFERENCES loans.account,
    number     integer NOT NULL CHECK (number > 0),
    amount     platform.amount NOT NULL CHECK (amount > 0),
    planned_on date NOT NULL,
    status     text NOT NULL CHECK (status IN ('waiting', 'paid', 'dropped')),
    paid_on    date,
    note       text,
    files      uuid[] NOT NULL DEFAULT '{}',
    change_id  uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (loan_id, number),
    CHECK ((status = 'paid') = (paid_on IS NOT NULL))
);

-- What happened to a loan. With the contract it gives the whole life of it, so
-- something that comes late or is taken back is only another list.
CREATE TABLE loans.event (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    loan_id   uuid NOT NULL REFERENCES loans.account,
    on_day    date NOT NULL,
    kind      text NOT NULL CHECK (kind IN ('pay', 'close', 'change', 'charge', 'waive', 'excuse')),
    amount    platform.amount NOT NULL DEFAULT 0 CHECK (amount >= 0),
    of        text CHECK (of IN ('penalty', 'fee', 'tax', 'interest', 'principal')),
    extra     text CHECK (extra IN ('next', 'last', 'all', 'hold', 'refund')),
    until_on  date,
    terms     jsonb,
    undone    boolean NOT NULL DEFAULT false,
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((kind = 'excuse') = (until_on IS NOT NULL)),
    CHECK ((kind = 'change') = (terms IS NOT NULL))
);
CREATE INDEX event_loan ON loans.event (loan_id, id);

-- What was booked on the principal of a loan, and for what it was.
CREATE TABLE loans.movement (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    loan_id       uuid NOT NULL,
    entry_id      uuid NOT NULL,
    event_id      uuid,
    kind          text NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount >= 0),
    -- Above zero the client owes less.
    principal     platform.amount NOT NULL DEFAULT 0,
    interest      platform.amount NOT NULL DEFAULT 0,
    fees          platform.amount NOT NULL DEFAULT 0,
    penalties     platform.amount NOT NULL DEFAULT 0,
    tax           platform.amount NOT NULL DEFAULT 0,
    balance       platform.amount NOT NULL CHECK (balance >= 0), -- principal after it
    business_date date NOT NULL,
    value_on      date NOT NULL,
    account_id    uuid,
    note          text,
    undoes        uuid
) PARTITION BY RANGE (id);
CREATE INDEX movement_loan ON loans.movement (loan_id, id);
CREATE INDEX movement_entry ON loans.movement (entry_id);
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('loans.movement', 'month', NULL, 3653);
SELECT platform.add_parts(120);

-- Applications whose guarantors and securities are still needed.
CREATE VIEW loans.binding AS
    SELECT a.id AS application_id FROM loans.application a
    WHERE a.stage IN ('offer', 'ready') OR a.stage = 'paid' AND EXISTS (SELECT FROM loans.account l WHERE l.application_id = a.id AND l.status IN ('active', 'written_off'));

-- What the institution has promised or paid out: approved loans that the client
-- did not refuse, what clients still owe, and the guarantees for both.
CREATE OR REPLACE VIEW loans.promised AS
    SELECT a.id AS application_id, a.product_id, a.currency, a.sector, p.client_id, p.approved AS amount, p.monthly, p.insider, false AS guarantee
    FROM loans.application a JOIN loans.part p ON p.application_id = a.id
    WHERE a.stage IN ('offer', 'ready') AND p.answer IS DISTINCT FROM 'no' AND NOT EXISTS (SELECT FROM loans.account l WHERE l.application_id = a.id AND l.client_id = p.client_id)
    UNION ALL
    SELECT coalesce(l.application_id, l.id), l.product_id, l.currency, l.sector, l.client_id, (l.principal + l.to_come + l.costs_owed)::numeric(24, 6), l.monthly::numeric(24, 6), l.insider, false
    FROM loans.account l WHERE l.status = 'active'
    UNION ALL
    SELECT a.id, a.product_id, a.currency, NULL, g.client_id, g.amount, 0, false, true
    FROM loans.application a JOIN loans.guarantor g ON g.application_id = a.id
    WHERE g.answer = 'yes' AND a.stage IN ('offer', 'ready')
    UNION ALL
    -- A guarantee is never for more than what is still owed.
    SELECT a.id, a.product_id, a.currency, NULL, g.client_id, least(g.amount, o.owed)::numeric(24, 6), 0, false, true
    FROM loans.application a JOIN loans.guarantor g ON g.application_id = a.id
        CROSS JOIN LATERAL (SELECT sum(l.principal + l.to_come + l.costs_owed) AS owed FROM loans.account l WHERE l.application_id = a.id AND l.status = 'active') o
    WHERE g.answer = 'yes' AND a.stage = 'paid' AND o.owed > 0;

GRANT SELECT ON loans.account, loans.tranche, loans.event, loans.movement, loans.binding TO binas_app;
GRANT INSERT ON loans.account, loans.tranche TO binas_app;
GRANT INSERT (id, loan_id, on_day, kind, amount, of, extra, until_on, terms, change_id), UPDATE (until_on, undone) ON loans.event TO binas_app;
GRANT INSERT (id, loan_id, entry_id, event_id, kind, amount, principal, interest, fees, penalties, tax, balance, business_date, value_on, account_id, note, undoes) ON loans.movement TO binas_app;
GRANT UPDATE (client_id, group_id, office_id, officer_id, money_id, booked, start_fees, status, closed_on, reason, well_paid, through, principal, to_come, owed, past, costs_owed, accrued, held, next_on, next_amount, last_on,
    late_days, group_days, late_most, monthly, version, change_id) ON loans.account TO binas_app;
GRANT UPDATE (status, paid_on, note, files, change_id) ON loans.tranche TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['account', 'tranche', 'event'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_delete BEFORE DELETE ON loans.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
    EXECUTE 'CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON loans.movement FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()';
END $$;
