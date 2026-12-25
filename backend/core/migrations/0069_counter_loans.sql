-- Loan payments in cash at the counter. A payment of the kind 'loan' has the
-- loan in the place of the account.
ALTER TABLE counter.payment DROP CONSTRAINT payment_kind_check;
ALTER TABLE counter.payment ADD CONSTRAINT payment_kind_check CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'loan'));
ALTER TABLE counter.payment ADD CONSTRAINT payment_loan_cash CHECK (kind <> 'loan' OR cash);
