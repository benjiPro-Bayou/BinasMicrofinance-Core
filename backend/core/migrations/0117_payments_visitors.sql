-- Piece 3G: somebody without an account pays a bill in cash. The name and the
-- phone stand with the payment. What did not arrive waits on an account of its
-- own, until the visitor fetches it once, in any branch.
ALTER TABLE payments.payment
    ALTER COLUMN account_id DROP NOT NULL,
    ALTER COLUMN client_id DROP NOT NULL,
    ADD COLUMN visitor       text CHECK (length(visitor) BETWEEN 1 AND 200),
    ADD COLUMN visitor_phone bytea,                -- sealed
    ADD COLUMN receipt       text,                 -- for the cash
    ADD COLUMN to_fetch      platform.amount NOT NULL DEFAULT 0 CHECK (to_fetch >= 0),
    ADD CONSTRAINT payment_payer CHECK ((account_id IS NULL) = (client_id IS NULL) AND (account_id IS NULL) = (visitor IS NOT NULL) AND (visitor IS NULL) = (visitor_phone IS NULL) AND (visitor IS NULL) = (receipt IS NULL)),
    ADD CONSTRAINT payment_fetch CHECK (to_fetch = 0 OR visitor IS NOT NULL);
GRANT UPDATE (to_fetch) ON payments.payment TO binas_app;
CREATE INDEX payment_receipt ON payments.payment (receipt) WHERE receipt IS NOT NULL;

CREATE TABLE payments.fetched (
    id            uuid PRIMARY KEY,
    payment_id    uuid NOT NULL,
    amount        platform.amount NOT NULL CHECK (amount > 0),
    office_id     uuid NOT NULL REFERENCES organisation.office,
    user_id       uuid NOT NULL,
    receipt       text NOT NULL,
    entry_id      uuid NOT NULL,
    business_date date NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX fetched_payment ON payments.fetched (payment_id);
GRANT SELECT, INSERT ON payments.fetched TO binas_app;
CREATE TRIGGER refuse_change BEFORE UPDATE OR DELETE ON payments.fetched FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
