-- Clients are warned before an account sleeps and before its money is moved
-- away. After many years the money goes to the authority.

-- The day of the last warning. One that is older than the present step does
-- not count.
ALTER TABLE accounts.account ADD COLUMN warned_on date, ADD COLUMN handover_id uuid;
GRANT UPDATE (warned_on, handover_id) ON accounts.account TO binas_app;
CREATE INDEX account_unclaimed ON accounts.account (currency, used_on, id) WHERE status = 'unclaimed';
CREATE INDEX account_handover ON accounts.account (handover_id, id) WHERE handover_id IS NOT NULL;

CREATE TABLE accounts.unclaimed_rule (
    one       boolean PRIMARY KEY DEFAULT true CHECK (one),
    authority text NOT NULL CHECK (length(authority) BETWEEN 1 AND 100),
    years     integer NOT NULL CHECK (years BETWEEN 1 AND 50),
    days      integer NOT NULL CHECK (days BETWEEN 0 AND 365), -- from the notice to the payment
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE (authority, years, days, version, change_id) ON accounts.unclaimed_rule TO binas_app;

-- One payment to the authority.
CREATE TABLE accounts.handover (
    id           uuid PRIMARY KEY,
    handed_on    date NOT NULL,
    published_on date NOT NULL,
    currency     text NOT NULL,
    amount       platform.amount NOT NULL CHECK (amount > 0),
    accounts     integer NOT NULL CHECK (accounts > 0),
    authority    text NOT NULL,
    payment_type uuid NOT NULL,
    reference    text NOT NULL,
    change_id    uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON accounts.handover TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON accounts.handover FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
