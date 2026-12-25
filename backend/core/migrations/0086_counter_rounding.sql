-- Cash goes in steps, the last payment of a loan does not. The client pays up
-- to the next step, and this says how much of the cash that was.
ALTER TABLE counter.payment ADD COLUMN rounded platform.amount NOT NULL DEFAULT 0;
ALTER TABLE counter.payment ADD CONSTRAINT payment_rounded CHECK (rounded = 0 OR kind = 'loan' AND sign(rounded) = sign(amount) AND abs(rounded) < abs(amount));
