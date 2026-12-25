-- Piece 2H: money that a client gets back after a complaint.
ALTER TABLE accounts.movement DROP CONSTRAINT movement_kind_check;
ALTER TABLE accounts.movement ADD CONSTRAINT movement_kind_check
    CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'interest', 'tax', 'overdraft', 'charge', 'charge_tax', 'opening', 'unclaimed', 'shares', 'dividend', 'loan', 'loan_payment', 'money_back'));
