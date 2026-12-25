-- Piece 2C: savings and deposit accounts. The ledger keeps the balance; here
-- is whose account it is, by which rules it goes, what moved and why, and the
-- interest that is earned and not yet paid in.

CREATE SCHEMA accounts;
GRANT USAGE ON SCHEMA accounts TO binas_app;

CREATE TABLE accounts.account (
    id            uuid PRIMARY KEY,
    kind          text NOT NULL CHECK (kind IN ('savings', 'fixed_deposit', 'recurring_deposit')),
    number        text NOT NULL,
    client_id     uuid NOT NULL,
    office_id     uuid NOT NULL,
    staff_id      uuid,
    product_id    uuid NOT NULL,
    currency      text NOT NULL,
    -- The ledger account of its balance. It stays when the product takes
    -- another one for new accounts.
    control_id    uuid NOT NULL,
    status        text NOT NULL CHECK (status IN ('pending', 'active', 'dormant', 'unclaimed', 'closed', 'withdrawn')),
    signing       text NOT NULL CHECK (signing IN ('any', 'two', 'all')),
    all_above     platform.amount,
    overdraft     platform.amount NOT NULL DEFAULT 0 CHECK (overdraft >= 0),
    -- Money that lies in the account for unclaimed money.
    unclaimed     platform.amount NOT NULL DEFAULT 0 CHECK (unclaimed >= 0),
    -- What only some accounts have: a child, a goal.
    details       jsonb NOT NULL CHECK (jsonb_typeof(details) = 'object'),
    opened_on     date NOT NULL,
    active_on     date,
    closed_on     date,
    -- The last day on which the client used it. Interest and fees do not count.
    used_on       date NOT NULL,
    reason        text,
    version       integer NOT NULL CHECK (version > 0),
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((status IN ('closed', 'withdrawn')) = (closed_on IS NOT NULL)),
    CHECK (status <> 'active' OR active_on IS NOT NULL)
) WITH (fillfactor = 90);
CREATE INDEX account_client ON accounts.account (client_id);
CREATE INDEX account_office ON accounts.account (office_id, id);
CREATE INDEX account_newest ON accounts.account (kind, status, id);
CREATE INDEX account_product ON accounts.account (product_id, status, used_on);
CREATE INDEX account_staff ON accounts.account (staff_id, id) WHERE staff_id IS NOT NULL;
GRANT SELECT, INSERT ON accounts.account TO binas_app;
GRANT UPDATE (client_id, office_id, staff_id, status, signing, all_above, overdraft, unclaimed, details, active_on, closed_on, used_on, reason, version, change_id) ON accounts.account TO binas_app;

-- Who else belongs to an account: further owners and people who may sign.
CREATE TABLE accounts.person (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    account_id uuid NOT NULL REFERENCES accounts.account,
    client_id  uuid NOT NULL,
    role       text NOT NULL CHECK (role IN ('owner', 'signer')),
    from_on    date NOT NULL,
    until_on   date CHECK (until_on >= from_on),
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX person_once ON accounts.person (account_id, client_id) WHERE until_on IS NULL;
CREATE INDEX person_client ON accounts.person (client_id) WHERE until_on IS NULL;
GRANT SELECT, INSERT (account_id, client_id, role, from_on, change_id), UPDATE (client_id, until_on) ON accounts.person TO binas_app;

-- What stops an account, or holds some of its money. Who set it must also end
-- it: the branch for a client, the compliance office for an order.
CREATE TABLE accounts.stop (
    id         uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts.account,
    source     text NOT NULL CHECK (source IN ('client', 'order', 'payment', 'loan', 'system')),
    what       text NOT NULL CHECK (what IN ('debit', 'credit', 'all', 'amount')),
    amount     platform.amount CHECK (amount > 0),
    reason     text NOT NULL,
    about_id   uuid,             -- the payment or the loan it is for
    from_on    date NOT NULL,
    until_on   date,             -- it ends by itself after this day
    ended_on   date,
    end_reason text,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((what = 'amount') = (amount IS NOT NULL))
);
CREATE INDEX stop_open ON accounts.stop (account_id) WHERE ended_on IS NULL;
CREATE INDEX stop_history ON accounts.stop (account_id, id);
CREATE INDEX stop_until ON accounts.stop (until_on, id) WHERE ended_on IS NULL AND until_on IS NOT NULL;
CREATE INDEX stop_about ON accounts.stop (about_id) WHERE ended_on IS NULL AND about_id IS NOT NULL;
GRANT SELECT, INSERT (id, account_id, source, what, amount, reason, about_id, from_on, until_on, change_id), UPDATE (ended_on, end_reason) ON accounts.stop TO binas_app;

-- Each movement of an account, in the order of booking. Its value day says
-- from which day on it counts for interest; it can lie before the booking.
CREATE TABLE accounts.movement (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    account_id    uuid NOT NULL,
    entry_id      uuid NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'interest', 'tax', 'overdraft', 'charge', 'charge_tax', 'opening', 'unclaimed')),
    amount        platform.amount NOT NULL CHECK (amount <> 0), -- above zero comes in
    balance       platform.amount,                              -- after it
    business_date date NOT NULL,
    value_on      date NOT NULL,
    part          smallint NOT NULL DEFAULT 0,                  -- which of several taxes
    other_id      uuid,                                         -- the other account of a transfer
    payment_type  uuid,
    charge_id     uuid,
    receipt       text,
    reference     text,
    note          text,
    undoes        uuid
) PARTITION BY RANGE (id);
CREATE INDEX movement_account ON accounts.movement (account_id, id);
CREATE INDEX movement_entry ON accounts.movement (entry_id);
INSERT INTO platform.split_table (name, period, keep_days, least_days) VALUES ('accounts.movement', 'month', NULL, 3653);
GRANT SELECT, INSERT (account_id, entry_id, kind, amount, balance, business_date, value_on, part, other_id, payment_type, charge_id, receipt, reference, note, undoes) ON accounts.movement TO binas_app;

-- An entry is taken back once.
CREATE TABLE accounts.undone (
    entry_id  uuid PRIMARY KEY,
    by_entry  uuid NOT NULL UNIQUE,
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON accounts.undone TO binas_app;

-- Interest since the last posting, exact and never rounded. One row for each
-- account that is open; the day end brings it one day further.
CREATE TABLE accounts.interest (
    account_id       uuid PRIMARY KEY REFERENCES accounts.account,
    began            date NOT NULL,
    through          date NOT NULL,          -- all days before this one are counted
    inside           numeric NOT NULL DEFAULT 0,
    numbers          numeric NOT NULL DEFAULT 0,
    days             integer NOT NULL DEFAULT 0,
    units            integer NOT NULL DEFAULT 0,
    sum              numeric NOT NULL DEFAULT 0,
    lowest           numeric NOT NULL DEFAULT 0,
    overdrawn        numeric NOT NULL DEFAULT 0,
    booked           numeric NOT NULL DEFAULT 0,
    booked_overdraft numeric NOT NULL DEFAULT 0,
    -- Something came later that counts from this day on, so the days since are
    -- counted again.
    again_from       date,
    CHECK (through >= began)
) WITH (fillfactor = 70);
GRANT SELECT, INSERT, UPDATE, DELETE ON accounts.interest TO binas_app;

-- Charges that an account owes. Those of a month or a year are there once.
CREATE TABLE accounts.due (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    account_id uuid NOT NULL REFERENCES accounts.account,
    charge_id  uuid NOT NULL,
    regular    boolean NOT NULL,
    due_on     date NOT NULL,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    taxes      numeric[] NOT NULL,           -- each by itself, in the order of the group
    total      platform.amount NOT NULL,
    status     text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'waived')),
    note       text,
    ended_on   date,
    entry_id   uuid,
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX due_once ON accounts.due (account_id, charge_id, due_on) WHERE regular;
CREATE INDEX due_of ON accounts.due (account_id, id);
CREATE INDEX due_open ON accounts.due (account_id) WHERE status = 'open';
GRANT SELECT, INSERT (id, account_id, charge_id, regular, due_on, amount, taxes, total, change_id), UPDATE (status, note, ended_on, entry_id) ON accounts.due TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['account', 'person', 'stop', 'due'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_delete BEFORE DELETE ON accounts.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['movement', 'undone'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON accounts.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;

SELECT platform.add_parts(120);
