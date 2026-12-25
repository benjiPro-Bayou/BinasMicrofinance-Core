-- Piece 2H: money from a security that was sold because a loan was not paid.
ALTER TABLE accounts.movement DROP CONSTRAINT movement_kind_check;
ALTER TABLE accounts.movement ADD CONSTRAINT movement_kind_check
    CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'interest', 'tax', 'overdraft', 'charge', 'charge_tax', 'opening', 'unclaimed', 'shares', 'dividend', 'loan', 'loan_payment', 'money_back', 'security_sale'));
