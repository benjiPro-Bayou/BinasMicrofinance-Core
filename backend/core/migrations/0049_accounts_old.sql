-- Piece 2C: accounts that come from another system.

-- The day on which an account came here. Its days before are not counted again.
ALTER TABLE accounts.account ADD brought_on date;

-- What the account had earned there and not got yet. A deposit that ends early
-- gets less for those days too, so the rate that it was earned with is kept.
ALTER TABLE accounts.interest ADD brought numeric NOT NULL DEFAULT 0 CHECK (brought >= 0);
ALTER TABLE accounts.interest ADD brought_rate numeric CHECK (brought_rate >= 0);
-- The part of it that does not earn interest itself yet.
ALTER TABLE accounts.interest ADD waits numeric NOT NULL DEFAULT 0;
