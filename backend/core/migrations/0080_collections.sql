-- Piece 2H: collection sheets. A loan officer writes down what a group or
-- clients gave. Nothing is booked until a teller has counted the cash.

CREATE SCHEMA collections;
GRANT USAGE ON SCHEMA collections TO binas_app;

CREATE TABLE collections.sheet (
    id          uuid PRIMARY KEY,
    office_id   uuid NOT NULL,
    group_id    uuid,              -- a group or a center
    officer_id  uuid,              -- or the clients without a group of an employee
    held_on     date NOT NULL,
    currency    text NOT NULL,
    loans       platform.amount NOT NULL CHECK (loans >= 0),
    savings     platform.amount NOT NULL CHECK (savings >= 0),
    lines       integer NOT NULL CHECK (lines BETWEEN 1 AND 300),
    came        jsonb NOT NULL,    -- who came to the meeting: client_id, group_id, came
    note        text CHECK (length(note) BETWEEN 1 AND 300),
    state       text NOT NULL CHECK (state IN ('open', 'received', 'returned', 'ended')),
    reason      text CHECK (length(reason) BETWEEN 1 AND 300),
    user_id     uuid NOT NULL,     -- who wrote it last
    made_at     timestamptz NOT NULL DEFAULT now(),
    received_by uuid,
    received_at timestamptz,
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT sheet_for CHECK ((group_id IS NULL) <> (officer_id IS NULL)),
    CONSTRAINT sheet_second CHECK ((state = 'received') = (received_by IS NOT NULL) AND (received_by IS NULL) = (received_at IS NULL) AND received_by IS DISTINCT FROM user_id)
);
CREATE INDEX sheet_office ON collections.sheet (office_id, id DESC);
CREATE INDEX sheet_open ON collections.sheet (office_id, id DESC) WHERE state = 'open';
CREATE UNIQUE INDEX sheet_group ON collections.sheet (group_id, held_on, currency) WHERE state IN ('open', 'returned') AND group_id IS NOT NULL;
CREATE UNIQUE INDEX sheet_officer ON collections.sheet (officer_id, held_on, currency) WHERE state IN ('open', 'returned') AND officer_id IS NOT NULL;
CREATE INDEX sheet_user ON collections.sheet (user_id, id DESC);
GRANT SELECT, INSERT, UPDATE (held_on, currency, loans, savings, lines, came, note, state, reason, user_id, received_by, received_at, version, change_id) ON collections.sheet TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON collections.sheet FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- A line of a sheet that is written again is replaced. When the cash came, it
-- names its payment at the counter and stays.
CREATE TABLE collections.line (
    sheet_id   uuid NOT NULL REFERENCES collections.sheet,
    n          integer NOT NULL,
    client_id  uuid NOT NULL,
    group_id   uuid,
    loan_id    uuid,
    account_id uuid,
    due        platform.amount,     -- of a loan, when it was written
    amount     platform.amount NOT NULL CHECK (amount > 0),
    payment_id uuid,
    PRIMARY KEY (sheet_id, n),
    CONSTRAINT line_for CHECK ((loan_id IS NULL) <> (account_id IS NULL))
);
CREATE UNIQUE INDEX line_loan ON collections.line (sheet_id, loan_id) WHERE loan_id IS NOT NULL;
CREATE UNIQUE INDEX line_account ON collections.line (sheet_id, account_id) WHERE account_id IS NOT NULL;
CREATE INDEX line_client ON collections.line (client_id);
GRANT SELECT, INSERT, DELETE, UPDATE (client_id, payment_id) ON collections.line TO binas_app;
CREATE FUNCTION collections.keep_booked() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.payment_id IS NOT NULL THEN
        RAISE EXCEPTION 'this line is booked';
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER keep_booked BEFORE DELETE ON collections.line FOR EACH ROW EXECUTE FUNCTION collections.keep_booked();

-- For reports. Only the offices of the reader, see 0022.
CREATE VIEW collections.reported AS
SELECT id AS sheet_id, office_id, group_id, officer_id, held_on, currency, loans::numeric AS loans, savings::numeric AS savings, lines, state, made_at, received_at
FROM collections.sheet;
CREATE VIEW report.collections_sheets WITH (security_barrier) AS
SELECT * FROM collections.reported WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM collections.reported WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));
GRANT SELECT ON report.collections_sheets TO binas_report;
