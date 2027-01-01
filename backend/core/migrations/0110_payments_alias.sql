-- Piece 3C: the alias with which the receiver at another bank was found, and who
-- paid when money came to an extra number.
ALTER TABLE payments.payment ADD alias text CHECK (length(alias) BETWEEN 1 AND 200);
ALTER TABLE payments.arrival ADD payer text CHECK (length(payer) BETWEEN 1 AND 150);
