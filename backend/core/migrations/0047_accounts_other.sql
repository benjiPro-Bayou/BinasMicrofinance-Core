-- Piece 2C: shares are paid from an account and dividends come into one.
ALTER TABLE accounts.movement DROP CONSTRAINT movement_kind_check;
ALTER TABLE accounts.movement ADD CONSTRAINT movement_kind_check
    CHECK (kind IN ('deposit', 'withdrawal', 'transfer', 'interest', 'tax', 'overdraft', 'charge', 'charge_tax', 'opening', 'unclaimed', 'shares', 'dividend'));
