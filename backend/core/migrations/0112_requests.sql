-- Piece 3F: what a client asks for in the app: a loan, an account, shares or a
-- correction of the own data. Nothing happens by itself. Staff look at it and
-- do the work in its own place, with its own checker.

CREATE SCHEMA requests;
GRANT USAGE ON SCHEMA requests TO binas_app;

CREATE TABLE requests.last (
    one    boolean PRIMARY KEY DEFAULT true CHECK (one),
    number bigint NOT NULL
);
INSERT INTO requests.last (number) VALUES (0);
GRANT SELECT, UPDATE (number) ON requests.last TO binas_app;

CREATE TABLE requests.request (
    id          uuid PRIMARY KEY,
    number      bigint NOT NULL CONSTRAINT request_number UNIQUE,
    client_id   uuid NOT NULL,
    office_id   uuid NOT NULL,
    what        text NOT NULL CHECK (what IN ('loan', 'savings', 'fixed_deposit', 'recurring_deposit', 'share', 'data')),
    product_id  uuid,
    sealed      bytea NOT NULL,       -- what the client wrote, closed
    asked_on    date NOT NULL,
    asked_at    timestamptz NOT NULL DEFAULT now(),
    state       text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'working', 'done', 'refused', 'withdrawn')),
    result_id   uuid,                 -- the loan application or the account that came of it
    answer      text CHECK (length(answer) BETWEEN 1 AND 500),
    answered_on date,
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CHECK ((what = 'data') = (product_id IS NULL)),
    CHECK ((state IN ('done', 'refused')) = (answered_on IS NOT NULL)),
    CHECK (state <> 'refused' OR answer IS NOT NULL),
    CHECK (state <> 'working' OR result_id IS NOT NULL)
);
CREATE INDEX request_open ON requests.request (id) WHERE state = 'open';
CREATE INDEX request_client ON requests.request (client_id, id DESC);
CREATE INDEX request_result ON requests.request (result_id) WHERE result_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (client_id, office_id, state, result_id, answer, answered_on, version, change_id) ON requests.request TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON requests.request FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
