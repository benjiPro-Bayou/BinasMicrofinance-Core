-- Piece 3K: which loans have a payment on a day.
CREATE INDEX account_next ON loans.account (next_on, id) WHERE status = 'active' AND next_on IS NOT NULL;
