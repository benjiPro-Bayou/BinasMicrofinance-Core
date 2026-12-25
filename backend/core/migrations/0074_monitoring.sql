-- Piece 2K: the compliance office looks at payments. Rules find what is
-- unusual, an alert has an owner and a decision, and a case holds alerts, notes
-- and papers. The database keeps:
--   * the rules read sums of a day for each client, and those are counted once;
--   * an alert is decided once, with a reason;
--   * what was written in a case is never changed.

CREATE SCHEMA monitoring;
GRANT USAGE ON SCHEMA monitoring TO binas_app;

CREATE TABLE monitoring.rule (
    rule      text PRIMARY KEY CHECK (rule IN ('unusual', 'many_small', 'in_and_out', 'slept')),
    active    boolean NOT NULL,
    amount    platform.amount NOT NULL CHECK (amount >= 0), -- in the base currency
    percent   integer CHECK (percent BETWEEN 1 AND 100),
    times     integer CHECK (times BETWEEN 2 AND 100),
    days      integer NOT NULL CHECK (days BETWEEN 1 AND 90),
    reason    text NOT NULL CHECK (length(reason) <= 300),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((percent IS NOT NULL) = (rule IN ('many_small', 'in_and_out'))),
    CHECK ((times IS NOT NULL) = (rule IN ('unusual', 'many_small')))
);
GRANT SELECT, INSERT, UPDATE (active, amount, percent, times, days, reason, version, change_id) ON monitoring.rule TO binas_app;

CREATE TABLE monitoring.setting (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    alerts    integer NOT NULL CHECK (alerts BETWEEN 1 AND 30), -- working days
    cases     integer NOT NULL CHECK (cases BETWEEN 1 AND 90),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (alerts, cases, version, change_id) ON monitoring.setting TO binas_app;

-- How far the movements were read. Keys grow with time, but a payment that
-- takes long is saved after a later one. So a time is chosen first, and what
-- lies before it is read when every transaction of that time is over.
CREATE TABLE monitoring.reader (
    one      boolean PRIMARY KEY DEFAULT true CHECK (one),
    after_id uuid NOT NULL,
    until_id uuid,
    mark     xid8,
    began    boolean NOT NULL DEFAULT false,
    CHECK ((until_id IS NULL) = (mark IS NULL))
);
-- What was booked before counts for what is usual.
INSERT INTO monitoring.reader (after_id) VALUES (platform.first_key_of(now() - interval '90 days'));
GRANT SELECT, UPDATE (after_id, until_id, mark, began) ON monitoring.reader TO binas_app;

-- What one client moved on one day, on all accounts and at all branches. Money
-- between the own accounts is left out. A payment that was taken back is
-- taken out of its own day again.
CREATE TABLE monitoring.day (
    client_id uuid NOT NULL,
    currency  text NOT NULL,
    on_day    date NOT NULL,
    money_in  numeric NOT NULL,
    money_out numeric NOT NULL,
    cash_in   numeric NOT NULL,
    cash_out  numeric NOT NULL,
    lent      numeric NOT NULL, -- loans that came into the accounts
    payments  integer NOT NULL,
    PRIMARY KEY (client_id, currency, on_day)
) WITH (fillfactor = 80);
CREATE INDEX day_old ON monitoring.day USING brin (on_day);
GRANT SELECT, INSERT, UPDATE, DELETE ON monitoring.day TO binas_app;

-- Accounts that slept and work again.
CREATE TABLE monitoring.woken (
    account_id uuid PRIMARY KEY,
    on_day     date NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON monitoring.woken TO binas_app;

-- The numbers of cases have no holes, so that nobody can say one was hidden.
CREATE TABLE monitoring.last (
    one    boolean PRIMARY KEY DEFAULT true CHECK (one),
    number bigint NOT NULL
);
INSERT INTO monitoring.last (number) VALUES (0);
GRANT SELECT, UPDATE (number) ON monitoring.last TO binas_app;

CREATE TABLE monitoring.inquiry (
    id         uuid PRIMARY KEY,
    number     bigint NOT NULL CONSTRAINT inquiry_number UNIQUE,
    client_id  uuid NOT NULL,
    office_id  uuid NOT NULL,
    reason     text NOT NULL CHECK (length(reason) BETWEEN 1 AND 2000),
    owner_id   uuid,
    opened_on  date NOT NULL,
    due_on     date NOT NULL,
    late_told  date,
    state      text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'reporting', 'closed')),
    choice     text CHECK (choice IN ('nothing', 'papers', 'risk', 'block', 'report')),
    report     text CHECK (length(report) BETWEEN 1 AND 5000),
    decided_by uuid REFERENCES platform.change, -- the change that made the report
    sent_on    date,
    receipt    text CHECK (length(receipt) BETWEEN 1 AND 60),
    version    integer NOT NULL CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK (state <> 'reporting' OR report IS NOT NULL),
    CHECK (state <> 'closed' OR choice IS NOT NULL),
    CHECK ((report IS NULL) = (decided_by IS NULL)),
    CHECK ((sent_on IS NULL) = (receipt IS NULL) AND (receipt IS NULL OR report IS NOT NULL AND state = 'closed'))
);
CREATE INDEX inquiry_open ON monitoring.inquiry (due_on, id) WHERE state <> 'closed';
CREATE INDEX inquiry_client ON monitoring.inquiry (client_id);
CREATE INDEX inquiry_sent ON monitoring.inquiry (sent_on) WHERE sent_on IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (client_id, office_id, owner_id, due_on, late_told, state, choice, report, decided_by, sent_on, receipt, version, change_id) ON monitoring.inquiry TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON monitoring.inquiry FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE monitoring.alert (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    number    bigint GENERATED ALWAYS AS IDENTITY,
    rule      text NOT NULL CHECK (rule IN ('unusual', 'many_small', 'in_and_out', 'slept')),
    client_id uuid NOT NULL,
    office_id uuid NOT NULL,
    currency  text NOT NULL,
    amount    numeric NOT NULL,
    usual     numeric,
    payments  integer NOT NULL,
    from_day  date NOT NULL,
    until_day date NOT NULL,
    found_at  timestamptz NOT NULL DEFAULT now(),
    owner_id  uuid, -- nothing: nobody has the right to decide it
    due_on    date NOT NULL,
    late_told date,
    state     text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'nothing', 'case')),
    reason    text CHECK (length(reason) BETWEEN 1 AND 500),
    inquiry_id   uuid REFERENCES monitoring.inquiry,
    version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((state = 'open') = (reason IS NULL)),
    CHECK ((state = 'case') = (inquiry_id IS NOT NULL))
);
CREATE UNIQUE INDEX alert_number ON monitoring.alert (number);
CREATE INDEX alert_open ON monitoring.alert (due_on, id) WHERE state = 'open';
CREATE INDEX alert_nobody ON monitoring.alert (id) WHERE state = 'open' AND owner_id IS NULL;
CREATE INDEX alert_client ON monitoring.alert (client_id, rule, until_day);
CREATE INDEX alert_inquiry ON monitoring.alert (inquiry_id) WHERE inquiry_id IS NOT NULL;
CREATE INDEX alert_rule ON monitoring.alert (rule, id);
GRANT SELECT, INSERT (rule, client_id, office_id, currency, amount, usual, payments, from_day, until_day, due_on, change_id),
    UPDATE (client_id, office_id, owner_id, late_told, state, reason, inquiry_id, version, change_id) ON monitoring.alert TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON monitoring.alert FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE monitoring.event (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    inquiry_id   uuid NOT NULL REFERENCES monitoring.inquiry,
    what      text NOT NULL CHECK (what IN ('opened', 'alert', 'note', 'passed', 'decided', 'receipt')),
    user_id   uuid NOT NULL,
    to_id     uuid,
    choice    text CHECK (choice IN ('nothing', 'papers', 'risk', 'block', 'report')),
    note      text CHECK (length(note) BETWEEN 1 AND 2000),
    files     uuid[] NOT NULL DEFAULT '{}',
    at        timestamptz NOT NULL DEFAULT now(),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX event_inquiry ON monitoring.event (inquiry_id, id);
GRANT SELECT, INSERT (inquiry_id, what, user_id, to_id, choice, note, files, change_id) ON monitoring.event TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON monitoring.event FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- There is no view for reports here: nobody outside the compliance office may
-- learn from a report that a case exists.
