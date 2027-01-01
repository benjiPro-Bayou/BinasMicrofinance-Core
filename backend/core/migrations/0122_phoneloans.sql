-- Piece 3I: loans that clients take on the phone without staff. Two persons
-- agreed to the rules; the program only follows them. The loan itself is one
-- like all others.

CREATE SCHEMA phoneloans;
GRANT USAGE ON SCHEMA phoneloans TO binas_app;

CREATE TABLE phoneloans.offer (
    id          uuid PRIMARY KEY,
    content     jsonb NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('cash', 'pay_later', 'advance')),
    currency    text NOT NULL,       -- of its product
    active      boolean NOT NULL,
    stopped_why text CHECK (stopped_why IS NULL OR NOT active),
    change_id   uuid NOT NULL REFERENCES platform.change,
    version     int NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON phoneloans.offer TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON phoneloans.offer FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- The yes of the client, signed by the phone.
CREATE TABLE phoneloans.taken (
    loan_id    uuid PRIMARY KEY,      -- of loans.account
    offer_id   uuid NOT NULL REFERENCES phoneloans.offer,
    offer_version int NOT NULL,
    client_id  uuid NOT NULL,
    account_id uuid NOT NULL,         -- that got the money
    terms      text NOT NULL,
    share      int CHECK (share BETWEEN 1 AND 100), -- of an advance
    shared_on  date,                  -- the last day whose share was taken
    payment_id uuid UNIQUE,           -- what it paid, of paying.payment
    phone      text NOT NULL,
    nonce      text NOT NULL,
    signature  bytea NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX taken_offer ON phoneloans.taken (offer_id);
CREATE INDEX taken_client ON phoneloans.taken (client_id);
CREATE INDEX taken_share ON phoneloans.taken (loan_id) WHERE share IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (client_id, shared_on) ON phoneloans.taken TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON phoneloans.taken FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
