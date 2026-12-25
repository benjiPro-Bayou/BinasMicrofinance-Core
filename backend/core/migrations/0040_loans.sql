-- Piece 2E, the first half: applications for loans, from the first talk to the
-- yes of the client. Paying out comes with the accounts (2C).

CREATE SCHEMA loans;
GRANT USAGE ON SCHEMA loans TO binas_app;

CREATE TABLE loans.application (
    id          uuid PRIMARY KEY,
    number      bigint GENERATED ALWAYS AS IDENTITY UNIQUE, -- for people; can have gaps
    client_id   uuid NOT NULL,          -- a person, a company or a group
    office_id   uuid NOT NULL REFERENCES organisation.office,
    officer_id  uuid NOT NULL,
    owner_id    uuid NOT NULL,          -- who works on it now
    product_id  uuid NOT NULL,
    currency    text NOT NULL,
    installments integer CHECK (installments > 0), -- nothing: the usual number
    rate        numeric(12, 6) CHECK (rate >= 0),
    payout_on   date NOT NULL,
    first_on    date,
    sector      text,
    employer    text,
    note        text,
    files       uuid[] NOT NULL,
    stage       text NOT NULL CHECK (stage IN ('contact', 'documents', 'checks', 'offer', 'ready', 'rejected', 'withdrawn')),
    stage_on    date NOT NULL,
    asked_on    date NOT NULL,
    approved_on date,
    offer_until date,
    committee   boolean NOT NULL DEFAULT false, -- it said the yes
    condition   text,
    reason      text,                   -- why it was rejected or withdrawn
    version     integer NOT NULL,
    change_id   uuid NOT NULL REFERENCES platform.change,
    CHECK ((stage IN ('offer', 'ready')) <= (approved_on IS NOT NULL AND offer_until IS NOT NULL)),
    CHECK ((stage IN ('rejected', 'withdrawn')) = (reason IS NOT NULL))
);
CREATE INDEX application_open ON loans.application (office_id, id) WHERE stage IN ('contact', 'documents', 'checks', 'offer', 'ready');
CREATE INDEX application_office ON loans.application (office_id, stage, id);
CREATE INDEX application_client ON loans.application (client_id, id);
CREATE INDEX application_owner ON loans.application (owner_id, id) WHERE stage IN ('contact', 'documents', 'checks', 'offer', 'ready');

-- One loan each: of the client alone, or of every member of a group.
CREATE TABLE loans.part (
    application_id uuid NOT NULL REFERENCES loans.application,
    client_id      uuid NOT NULL,
    position       integer NOT NULL,
    asked          numeric(24, 6) NOT NULL CHECK (asked > 0),
    approved       numeric(24, 6) CHECK (approved > 0),
    purpose        text,
    income         numeric(24, 6) CHECK (income >= 0),
    expenses       numeric(24, 6) CHECK (expenses >= 0),
    other_loans    numeric(24, 6) CHECK (other_loans >= 0),
    insider        boolean NOT NULL,    -- a member of staff or a director
    monthly        numeric(24, 6) NOT NULL, -- what the loan takes in a month
    contract       jsonb,               -- the whole terms, kept from the approval on
    terms_from     jsonb,
    answer         text CHECK (answer IN ('yes', 'no')),
    answered_on    date,
    language       text,
    read_out       boolean,
    facts          jsonb,               -- the sheet as the client saw it
    files          uuid[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (application_id, client_id),
    CHECK ((approved IS NULL) = (contract IS NULL) AND (contract IS NULL) = (terms_from IS NULL)),
    CHECK ((answer IS NULL) = (answered_on IS NULL) AND (answer IS NULL) = (facts IS NULL)),
    CHECK (answer IS NULL OR approved IS NOT NULL)
);
CREATE INDEX part_client ON loans.part (client_id);

CREATE TABLE loans.guarantor (
    application_id uuid NOT NULL REFERENCES loans.application,
    client_id      uuid NOT NULL,
    position       integer NOT NULL,
    amount         numeric(24, 6) NOT NULL CHECK (amount > 0),
    relationship   text NOT NULL,
    answer         text NOT NULL CHECK (answer IN ('waiting', 'yes', 'no')),
    PRIMARY KEY (application_id, client_id)
);
CREATE INDEX guarantor_client ON loans.guarantor (client_id);

CREATE TABLE loans.security (
    application_id uuid NOT NULL REFERENCES loans.application,
    item_id        uuid NOT NULL,       -- of collateral.item
    client_id      uuid NOT NULL,       -- its owner
    position       integer NOT NULL,
    name           text NOT NULL,
    amount         numeric(24, 6) NOT NULL CHECK (amount > 0), -- of its lending value
    PRIMARY KEY (application_id, item_id)
);
CREATE INDEX security_item ON loans.security (item_id);

-- Each stage with who worked on it.
CREATE TABLE loans.step (
    id             uuid PRIMARY KEY DEFAULT uuidv7(),
    application_id uuid NOT NULL REFERENCES loans.application,
    stage          text NOT NULL,
    owner_id       uuid NOT NULL,
    on_day         date NOT NULL,
    user_id        uuid NOT NULL,
    reason         text,
    change_id      uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX step_application ON loans.step (application_id, id);

-- Who counts as one borrower. Without another client: a director.
CREATE TABLE loans.connection (
    id        uuid PRIMARY KEY,
    client_id uuid NOT NULL,
    with_id   uuid CHECK (with_id <> client_id),
    why       text NOT NULL CHECK (why IN ('same_owner', 'family', 'same_money', 'guarantee', 'director')),
    note      text,
    since     date NOT NULL,
    until     date,
    version   integer NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK ((why = 'director') = (with_id IS NULL))
);
CREATE UNIQUE INDEX connection_once ON loans.connection (least(client_id, with_id), greatest(client_id, with_id)) WHERE until IS NULL AND with_id IS NOT NULL;
CREATE UNIQUE INDEX director_once ON loans.connection (client_id) WHERE until IS NULL AND with_id IS NULL;
CREATE INDEX connection_client ON loans.connection (client_id);
CREATE INDEX connection_with ON loans.connection (with_id);

CREATE TABLE loans.rule (
    version   integer PRIMARY KEY,
    content   jsonb NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);

-- What the institution has promised: approved loans that the client did not
-- refuse, and the guarantees for them. Loans that were paid out will come from
-- their accounts.
CREATE VIEW loans.promised AS
    SELECT a.id AS application_id, a.product_id, a.currency, a.sector, p.client_id, p.approved AS amount, p.monthly, p.insider, false AS guarantee
    FROM loans.application a JOIN loans.part p ON p.application_id = a.id
    WHERE a.stage IN ('offer', 'ready') AND p.answer IS DISTINCT FROM 'no'
    UNION ALL
    SELECT a.id, a.product_id, a.currency, NULL, g.client_id, g.amount, 0, false, true
    FROM loans.application a JOIN loans.guarantor g ON g.application_id = a.id
    WHERE a.stage IN ('offer', 'ready') AND g.answer = 'yes';

GRANT SELECT ON ALL TABLES IN SCHEMA loans TO binas_app;
GRANT INSERT ON loans.application, loans.part, loans.guarantor, loans.security, loans.step, loans.connection, loans.rule TO binas_app;
GRANT UPDATE (client_id, office_id, officer_id, owner_id, product_id, currency, installments, rate, payout_on, first_on, sector, employer, note, files, stage, stage_on, approved_on, offer_until, committee, condition, reason, version, change_id) ON loans.application TO binas_app;
GRANT UPDATE (client_id) ON loans.part, loans.guarantor, loans.security TO binas_app;
-- The form of an application is written anew each time; what was before is in the audit trail.
GRANT DELETE ON loans.part, loans.guarantor, loans.security TO binas_app;
GRANT UPDATE (client_id, with_id, why, note, until, version, change_id) ON loans.connection TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON loans.application FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON loans.connection FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON loans.step FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON loans.rule FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
