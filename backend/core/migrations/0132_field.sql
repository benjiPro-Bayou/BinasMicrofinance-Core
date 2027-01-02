-- Piece 3L: the field app. Phones of staff, what officers collect and pay out
-- outside the office, and whom they visit.

CREATE SCHEMA field;
GRANT USAGE ON SCHEMA field TO binas_app;

CREATE TABLE field.rule (
    one           boolean PRIMARY KEY DEFAULT true CHECK (one),
    most_cash     platform.amount NOT NULL CHECK (most_cash > 0), -- in the currency of the institution
    offline_hours integer NOT NULL CHECK (offline_hours BETWEEN 1 AND 168),
    lock_minutes  integer NOT NULL CHECK (lock_minutes BETWEEN 1 AND 60),
    password_days integer NOT NULL CHECK (password_days BETWEEN 1 AND 90),
    change_id     uuid NOT NULL REFERENCES platform.change,
    version       integer NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON field.rule TO binas_app;

CREATE TABLE field.challenge (
    hash    bytea PRIMARY KEY,
    ends_at timestamptz NOT NULL
);
CREATE INDEX challenge_ends ON field.challenge (ends_at);
GRANT SELECT, INSERT, DELETE ON field.challenge TO binas_app;

CREATE TABLE field.phone (
    id         uuid PRIMARY KEY,
    number     bigint GENERATED ALWAYS AS IDENTITY UNIQUE, -- begins the numbers of its receipts
    user_id    uuid NOT NULL,
    office_id  uuid NOT NULL,
    key        bytea NOT NULL,       -- public, P-256
    store      bytea NOT NULL,       -- sealed: opens the data on the phone
    model      text NOT NULL CHECK (length(model) BETWEEN 1 AND 80),
    system     text NOT NULL CHECK (length(system) BETWEEN 1 AND 60),
    app        text NOT NULL CHECK (length(app) BETWEEN 1 AND 40),
    state      text NOT NULL CHECK (state IN ('waiting', 'active', 'blocked')),
    reason     text CHECK (length(reason) BETWEEN 1 AND 300),
    made_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    proved_at  timestamptz NOT NULL DEFAULT clock_timestamp(), -- password and code
    seen_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    decided_by uuid,
    erased_at  timestamptz,          -- the blocked phone asked, and heard it
    version    integer NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT phone_second CHECK (state = 'waiting' OR decided_by IS NOT NULL AND (state <> 'active' OR decided_by <> user_id))
);
CREATE UNIQUE INDEX phone_key ON field.phone (key);
CREATE UNIQUE INDEX phone_of_user ON field.phone (user_id) WHERE state = 'active';
CREATE INDEX phone_office ON field.phone (office_id, id DESC);
GRANT SELECT, INSERT, UPDATE (state, reason, proved_at, seen_at, decided_by, erased_at, version, change_id, app, system) ON field.phone TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON field.phone FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Cash that a client gave. It is in the hand of the officer when it arrives
-- here, so it is always kept; what does not fit is marked and decided later.
CREATE TABLE field.collection (
    id          uuid PRIMARY KEY,
    user_id     uuid NOT NULL,
    employee_id uuid NOT NULL,
    office_id   uuid NOT NULL,
    phone_id    uuid NOT NULL REFERENCES field.phone,
    receipt     integer NOT NULL CHECK (receipt > 0),
    client_id   uuid NOT NULL,
    loan_id     uuid,
    account_id  uuid,
    currency    text NOT NULL,
    amount      platform.amount NOT NULL CHECK (amount > 0),
    paid_by     text CHECK (length(paid_by) BETWEEN 1 AND 120),
    note        text CHECK (length(note) BETWEEN 1 AND 300),
    taken_at    timestamptz NOT NULL,   -- by the clock of the phone
    came_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    problem     text CHECK (length(problem) BETWEEN 1 AND 300),
    reason      text CHECK (length(reason) BETWEEN 1 AND 300), -- of a correction
    state       text NOT NULL CHECK (state IN ('held', 'handed', 'booked', 'cancelled')),
    sheet_id    uuid,
    version     integer NOT NULL,
    change_id   uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT collection_for CHECK ((loan_id IS NULL) <> (account_id IS NULL)),
    CONSTRAINT collection_sheet CHECK ((state IN ('handed', 'booked')) = (sheet_id IS NOT NULL))
);
CREATE UNIQUE INDEX collection_receipt ON field.collection (phone_id, receipt);
CREATE INDEX collection_user ON field.collection (user_id, id DESC);
CREATE INDEX collection_open ON field.collection (user_id, currency) WHERE state IN ('held', 'handed');
CREATE INDEX collection_sheet_of ON field.collection (sheet_id) WHERE sheet_id IS NOT NULL;
CREATE INDEX collection_client ON field.collection (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, loan_id, account_id, amount, problem, reason, state, sheet_id, version, change_id) ON field.collection TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON field.collection FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Withdrawals that an officer paid from collected cash, after somebody else
-- said yes. Each is booked already; the teller settles it with the sheet.
CREATE TABLE field.payout (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL,
    office_id  uuid NOT NULL,
    client_id  uuid NOT NULL,
    account_id uuid NOT NULL,
    currency   text NOT NULL,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    made_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    sheet_id   uuid,
    settled    boolean NOT NULL DEFAULT false CHECK (NOT settled OR sheet_id IS NOT NULL),
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX payout_open ON field.payout (user_id, currency) WHERE NOT settled;
CREATE INDEX payout_user ON field.payout (user_id, id DESC);
CREATE INDEX payout_sheet ON field.payout (sheet_id) WHERE sheet_id IS NOT NULL;
CREATE INDEX payout_client ON field.payout (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, sheet_id, settled) ON field.payout TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON field.payout FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE field.visit (
    id        uuid PRIMARY KEY,
    user_id   uuid NOT NULL,
    office_id uuid NOT NULL,
    client_id uuid NOT NULL,        -- a person, a group or a center
    day       date NOT NULL,
    purpose   text NOT NULL CHECK (length(purpose) BETWEEN 1 AND 120),
    state     text NOT NULL CHECK (state IN ('planned', 'done', 'missed')),
    note      text CHECK (length(note) BETWEEN 1 AND 300),
    version   integer NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX visit_user ON field.visit (user_id, day);
CREATE INDEX visit_office ON field.visit (office_id, day);
CREATE INDEX visit_client ON field.visit (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, day, purpose, state, note, version, change_id) ON field.visit TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON field.visit FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
