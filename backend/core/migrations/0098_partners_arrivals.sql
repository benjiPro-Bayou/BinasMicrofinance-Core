-- Piece 3A, third part: a test payment that a partner sends to us.

ALTER TABLE partners.test DROP CONSTRAINT test_kind_check, ADD CONSTRAINT test_kind_check CHECK (kind IN ('name_check', 'accepted', 'refused', 'no_answer', 'received'));
-- Nobody of ours runs the test when the partner sends it.
ALTER TABLE partners.test ALTER COLUMN user_id DROP NOT NULL;
