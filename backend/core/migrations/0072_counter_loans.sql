-- Loan payments in cash at the counter. A payment of the kind 'loan' has the
-- loan in the place of the account.
ALTER TABLE counter.payment DROP CONSTRAINT payment_kind_check;
ALTER TABLE counter.payment ADD CONSTRAINT payment_kind_check CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'loan'));
ALTER TABLE counter.payment ADD CONSTRAINT payment_loan_cash CHECK (kind <> 'loan' OR cash);

-- The receipt says that a movement was cash. Only the counter takes it back.
ALTER TABLE loans.movement ADD COLUMN receipt text;
ALTER TABLE loans.movement ADD CONSTRAINT movement_cash CHECK (receipt IS NULL OR account_id IS NULL AND entry_id IS NOT NULL);
GRANT INSERT (receipt) ON loans.movement TO binas_app;
