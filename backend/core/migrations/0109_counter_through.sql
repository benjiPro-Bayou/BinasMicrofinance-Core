-- Piece 3C: the alias or the extra number with which a payment at the counter
-- found its receiver. The receipt shows it in place of the account.
ALTER TABLE counter.payment ADD through text CHECK (length(through) BETWEEN 1 AND 320);
