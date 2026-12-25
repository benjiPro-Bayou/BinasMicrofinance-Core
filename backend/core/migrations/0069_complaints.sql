-- Piece 2H: complaints of clients. Each has a number, one person who answers it
-- and a last day. The person whom it is about never answers it.

CREATE SCHEMA complaints;
GRANT USAGE ON SCHEMA complaints TO binas_app;

CREATE TABLE complaints.rule (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    days      integer NOT NULL CHECK (days BETWEEN 1 AND 60), -- working days
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (days, version, change_id) ON complaints.rule TO binas_app;

-- The numbers have no holes, so that nobody can say one was hidden.
CREATE TABLE complaints.last (
    one    boolean PRIMARY KEY DEFAULT true CHECK (one),
    number bigint NOT NULL
);
INSERT INTO complaints.last (number) VALUES (0);
GRANT SELECT, UPDATE (number) ON complaints.last TO binas_app;

CREATE TABLE complaints.complaint (
    id          uuid PRIMARY KEY,
    number      bigint NOT NULL CONSTRAINT complaint_number UNIQUE,
    client_id   uuid NOT NULL,
    office_id   uuid NOT NULL,
    came        text NOT NULL CHECK (came IN ('branch', 'phone', 'letter', 'other_person')),
    about       text NOT NULL CHECK (about IN ('payment', 'loan', 'fee', 'account', 'person', 'other')),
    person_id   uuid,                 -- the member of staff whom it is about
    way         text NOT NULL CHECK (way IN ('sms', 'phone', 'letter')),
    said        text NOT NULL CHECK (length(said) BETWEEN 1 AND 2000),
    files       uuid[] NOT NULL DEFAULT '{}',
    owner_id    uuid NOT NULL,        -- the user who answers it
    taken_on    date NOT NULL,
    taken_at    timestamptz NOT NULL DEFAULT now(),
    due_on      date NOT NULL,
    late_told   boolean NOT NULL DEFAULT false,
    state       text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'answered')),
    result      text CHECK (result IN ('right', 'partly', 'not_right')),
    answer      text CHECK (length(answer) BETWEEN 1 AND 500),
    lesson      text CHECK (length(lesson) BETWEEN 1 AND 500),
    money_back  platform.amount CHECK (money_back > 0),
    currency    text,
    account_id  uuid,
    answered_on date,
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CHECK ((about = 'person') = (person_id IS NOT NULL)),
    CHECK ((state = 'answered') = (result IS NOT NULL AND answer IS NOT NULL AND answered_on IS NOT NULL)),
    CHECK ((money_back IS NULL) = (account_id IS NULL) AND (money_back IS NULL) = (currency IS NULL)),
    CHECK (money_back IS NULL OR result <> 'not_right')
);
CREATE INDEX complaint_open ON complaints.complaint (due_on, id) WHERE state = 'open';
CREATE INDEX complaint_answered ON complaints.complaint (answered_on DESC, id DESC) WHERE state = 'answered';
CREATE INDEX complaint_owner ON complaints.complaint (owner_id) WHERE state = 'open';
CREATE INDEX complaint_client ON complaints.complaint (client_id);
GRANT SELECT, INSERT, UPDATE (client_id, office_id, owner_id, late_told, state, result, answer, lesson, money_back, currency, account_id, answered_on, version, change_id) ON complaints.complaint TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON complaints.complaint FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE complaints.event (
    id           uuid PRIMARY KEY,
    complaint_id uuid NOT NULL REFERENCES complaints.complaint,
    what         text NOT NULL CHECK (what IN ('taken', 'passed', 'answered')),
    user_id      uuid NOT NULL,
    to_id        uuid,
    note         text CHECK (length(note) BETWEEN 1 AND 300),
    at           timestamptz NOT NULL DEFAULT now(),
    change_id    uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX event_complaint ON complaints.event (complaint_id, id);
GRANT SELECT, INSERT ON complaints.event TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON complaints.event FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- What reports may read. The words of the client stay out.
CREATE VIEW complaints.reported AS
SELECT id AS complaint_id, 'C-' || number AS number, client_id, office_id, came, about, way, taken_on, due_on, state, result, answered_on, money_back::numeric AS money_back, currency,
    answered_on > due_on AS answered_late
FROM complaints.complaint;
CREATE VIEW report.complaints_complaints WITH (security_barrier) AS
SELECT * FROM complaints.reported WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM complaints.reported WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));
GRANT SELECT ON report.complaints_complaints TO binas_report;
