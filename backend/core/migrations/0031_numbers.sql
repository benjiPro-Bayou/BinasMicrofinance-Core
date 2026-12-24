-- Piece 2B: numbers of old systems. One can count groups and centers apart, so
-- that a group there has the same number as a person, and the first clients
-- often have only one or two digits.
ALTER TABLE numbers.given DROP CONSTRAINT given_family_check, ADD CONSTRAINT given_family_check CHECK (family IN ('account', 'client', 'group', 'center'));
ALTER TABLE numbers.given DROP CONSTRAINT given_number_check, ADD CONSTRAINT given_number_check CHECK (number ~ '^[0-9A-Z]{1,34}$');
