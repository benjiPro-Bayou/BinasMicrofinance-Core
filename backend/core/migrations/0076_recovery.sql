-- Piece 2H: loans that are paid late. Every such loan has a next step by its
-- late days; the history says who did what, and what the client promised.

CREATE SCHEMA recovery;
GRANT USAGE ON SCHEMA recovery TO binas_app;

CREATE TABLE recovery.rule (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    steps     jsonb NOT NULL,
    broken    integer NOT NULL CHECK (broken BETWEEN 1 AND 10),
    from_time time NOT NULL,
    until     time NOT NULL CHECK (until > from_time),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (steps, broken, from_time, until, version, change_id) ON recovery.rule TO binas_app;

-- One time that a loan was late, from the first late day until it is paid.
CREATE TABLE recovery.late (
    id         uuid PRIMARY KEY,
    loan_id    uuid NOT NULL,
    client_id  uuid NOT NULL,
    office_id  uuid NOT NULL,
    officer_id uuid NOT NULL,
    currency   text NOT NULL,
    began_on   date NOT NULL,
    over_on    date,
    lost       boolean NOT NULL DEFAULT false, -- written off, and the client still owes it
    done_days  integer NOT NULL DEFAULT 0 CHECK (done_days >= 0), -- the step of this day was done
    broken     integer NOT NULL DEFAULT 0 CHECK (broken >= 0),
    broken_on  date,
    wait_until date,
    step       text CHECK (step IN ('message', 'call', 'visit', 'letter', 'notice', 'decision')),
    step_days  integer,
    step_who   text CHECK (step_who IN ('system', 'officer', 'manager', 'committee')),
    step_from  date,
    step_before date,
    through    date NOT NULL,      -- worked out for the morning of this day
    version    integer NOT NULL CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((step IS NULL) = (step_who IS NULL) AND (step IS NULL) = (step_from IS NULL) AND (step IS NULL) = (step_before IS NULL) AND (step IS NULL) = (step_days IS NULL))
) WITH (fillfactor = 80);
CREATE UNIQUE INDEX late_now ON recovery.late (loan_id) WHERE over_on IS NULL;
CREATE INDEX late_loan ON recovery.late (loan_id, id);
CREATE INDEX late_night ON recovery.late (office_id, loan_id) WHERE over_on IS NULL;
CREATE INDEX late_step ON recovery.late (step_before, id) WHERE over_on IS NULL AND step IS NOT NULL;
CREATE INDEX late_officer ON recovery.late (officer_id, step_before, id) WHERE over_on IS NULL AND step IS NOT NULL;
CREATE INDEX late_client ON recovery.late (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, office_id, officer_id, over_on, lost, done_days, broken, broken_on, wait_until, step, step_days, step_who, step_from, step_before, through, version, change_id) ON recovery.late TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON recovery.late FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What happened. Nobody changes it afterwards.
CREATE TABLE recovery.event (
    id        uuid PRIMARY KEY,
    late_id   uuid NOT NULL REFERENCES recovery.late,
    loan_id   uuid NOT NULL,
    office_id uuid NOT NULL,
    what      text NOT NULL CHECK (what IN ('late', 'message', 'contact', 'letter', 'decision', 'promise_kept', 'promise_broken', 'over', 'court', 'taken', 'sold', 'returned')),
    on_day    date NOT NULL,
    at        timestamptz NOT NULL DEFAULT now(),
    user_id   uuid,                -- nobody: the system
    how       text CHECK (how IN ('call', 'visit', 'branch')),
    at_time   time,
    outside   boolean NOT NULL DEFAULT false, -- of the hours that are allowed
    who       text CHECK (who IN ('client', 'guarantor', 'family', 'nobody')),
    reason    text CHECK (reason IN ('illness', 'bad_sales', 'lost_job', 'harvest', 'disagrees', 'moved', 'other')),
    letter    text CHECK (letter IN ('first', 'second', 'guarantor', 'last')),
    way       text CHECK (way IN ('paper', 'sms')),
    to_id     uuid,
    title     text,
    decision  text CHECK (decision IN ('new_terms', 'guarantor', 'security', 'court', 'write_off', 'wait')),
    until     date,
    words     text CHECK (length(words) BETWEEN 1 AND 4000),
    files     uuid[] NOT NULL DEFAULT '{}',
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((what = 'contact') = (how IS NOT NULL) AND (what = 'contact') = (who IS NOT NULL) AND (what = 'contact') = (at_time IS NOT NULL)),
    CHECK ((what = 'letter') = (letter IS NOT NULL) AND (what = 'letter') = (way IS NOT NULL) AND (what = 'letter') = (to_id IS NOT NULL)),
    CHECK ((what = 'decision') = (decision IS NOT NULL))
);
CREATE INDEX event_loan ON recovery.event (loan_id, id);
CREATE INDEX event_letter ON recovery.event (id) WHERE what = 'letter';
CREATE INDEX event_to ON recovery.event (to_id) WHERE to_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (to_id) ON recovery.event TO binas_app; -- when two clients are joined
CREATE TRIGGER refuse_delete BEFORE DELETE ON recovery.event FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE recovery.promise (
    id        uuid PRIMARY KEY,    -- payments after it have a later number
    late_id   uuid NOT NULL REFERENCES recovery.late,
    loan_id   uuid NOT NULL,
    client_id uuid NOT NULL,
    office_id uuid NOT NULL,
    event_id  uuid NOT NULL REFERENCES recovery.event,
    currency  text NOT NULL,
    amount    platform.amount NOT NULL CHECK (amount > 0),
    made_on   date NOT NULL,
    pay_on    date NOT NULL CHECK (pay_on >= made_on),
    remind    boolean NOT NULL,
    reminded  boolean NOT NULL DEFAULT false,
    state     text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'kept', 'broken', 'replaced')),
    paid      platform.amount,
    ended_on  date,
    CHECK ((state = 'waiting') = (ended_on IS NULL))
);
CREATE UNIQUE INDEX promise_waits ON recovery.promise (late_id) WHERE state = 'waiting';
CREATE INDEX promise_day ON recovery.promise (pay_on, id);
CREATE INDEX promise_loan ON recovery.promise (loan_id, id);
CREATE INDEX promise_ended ON recovery.promise (ended_on) WHERE state IN ('kept', 'broken');
CREATE INDEX promise_client ON recovery.promise (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, reminded, state, paid, ended_on) ON recovery.promise TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON recovery.promise FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- A loan has at most one case in court. Each step of it is in the history.
CREATE TABLE recovery.court (
    loan_id   uuid PRIMARY KEY,
    office_id uuid NOT NULL,
    court     text NOT NULL CHECK (length(court) BETWEEN 1 AND 200),
    number    text NOT NULL CHECK (length(number) BETWEEN 1 AND 60),
    state     text NOT NULL CHECK (state IN ('open', 'won', 'lost', 'settled')),
    next_on   date,
    costs     platform.amount NOT NULL CHECK (costs >= 0),
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK (next_on IS NULL OR state = 'open')
);
CREATE INDEX court_next ON recovery.court (next_on, loan_id) WHERE state = 'open';
GRANT SELECT, INSERT, UPDATE (office_id, court, number, state, next_on, costs, version, change_id) ON recovery.court TO binas_app;

-- Security that was taken because a loan is not paid.
CREATE TABLE recovery.security (
    loan_id     uuid NOT NULL,
    item_id     uuid NOT NULL,       -- of collateral.item
    client_id   uuid NOT NULL,       -- its owner
    office_id   uuid NOT NULL,
    name        text NOT NULL,
    currency    text NOT NULL,
    state       text NOT NULL CHECK (state IN ('taken', 'sold', 'returned')),
    taken_on    date NOT NULL,
    ended_on    date,
    buyer       text CHECK (length(buyer) BETWEEN 1 AND 200),
    price       platform.amount CHECK (price > 0),
    costs       platform.amount CHECK (costs >= 0),
    to_loan     platform.amount CHECK (to_loan >= 0),
    back        platform.amount CHECK (back >= 0),
    account_id  uuid,
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (loan_id, item_id),
    CHECK ((state = 'taken') = (ended_on IS NULL)),
    CHECK ((state = 'sold') = (price IS NOT NULL AND costs IS NOT NULL AND to_loan IS NOT NULL AND back IS NOT NULL AND account_id IS NOT NULL AND buyer IS NOT NULL)),
    -- What is left goes back to the owner, all of it.
    CHECK (state <> 'sold' OR price = costs + to_loan + back)
);
CREATE INDEX security_client ON recovery.security (client_id);
CREATE UNIQUE INDEX security_item ON recovery.security (item_id) WHERE state <> 'returned';
GRANT SELECT, INSERT, UPDATE (client_id, state, taken_on, ended_on, buyer, price, costs, to_loan, back, account_id, version, change_id) ON recovery.security TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON recovery.security FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What clients must hear. It is sent soon after the night.
CREATE TABLE recovery.tell (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id uuid NOT NULL,
    kind      text NOT NULL,
    fields    jsonb NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON recovery.tell TO binas_app;

-- What reports may read. What was said and written stays out.
CREATE VIEW recovery.reported AS
SELECT id AS late_id, loan_id, client_id, office_id, officer_id, currency, began_on, over_on, lost, broken AS broken_promises, step AS next_step, step_who AS next_who, step_from AS next_from, step_before AS next_before
FROM recovery.late;
CREATE VIEW report.recovery_late WITH (security_barrier) AS
SELECT * FROM recovery.reported WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM recovery.reported WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));
CREATE VIEW recovery.reported_promises AS
SELECT id AS promise_id, late_id, loan_id, client_id, office_id, currency, amount::numeric AS amount, made_on, pay_on, state, paid::numeric AS paid, ended_on
FROM recovery.promise;
CREATE VIEW report.recovery_promises WITH (security_barrier) AS
SELECT * FROM recovery.reported_promises WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM recovery.reported_promises WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));
GRANT SELECT ON report.recovery_late, report.recovery_promises TO binas_report;
