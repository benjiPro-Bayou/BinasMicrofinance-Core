-- Piece 3J: payments in online banking. A payment to somebody who is new for
-- this client is lower for some days. It counts from the first payment.

ALTER TABLE paying.payment ADD COLUMN receiver bytea; -- a print of who got it, so that it can be found again
CREATE INDEX payment_receiver ON paying.payment (client_id, receiver, business_date) WHERE receiver IS NOT NULL;

CREATE TABLE paying.rule (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    new_days  integer NOT NULL CHECK (new_days BETWEEN 0 AND 60),
    new_most  platform.amount NOT NULL CHECK (new_most >= 0), -- in the base currency, in all these days together
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (new_days, new_most, version, change_id) ON paying.rule TO binas_app;
