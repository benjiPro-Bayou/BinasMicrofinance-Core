-- Piece 2E, the second half: what a loan brings to a savings account and takes
-- from it.
ALTER TABLE accounts.movement DROP CONSTRAINT movement_kind_check;
ALTER TABLE accounts.movement ADD CONSTRAINT movement_kind_check
    CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'interest', 'tax', 'overdraft', 'charge', 'charge_tax', 'opening', 'unclaimed', 'shares', 'dividend', 'loan', 'loan_payment'));
