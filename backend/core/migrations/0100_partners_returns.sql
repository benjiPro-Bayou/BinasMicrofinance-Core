-- Piece 3A, fourth part: the test of a payment that is given back.
ALTER TABLE partners.test DROP CONSTRAINT test_kind_check, ADD CONSTRAINT test_kind_check CHECK (kind IN ('name_check', 'accepted', 'refused', 'no_answer', 'received', 'returned'));
