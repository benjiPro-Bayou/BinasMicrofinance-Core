-- Piece 3B: what was filled in goes to the partner each time it is asked. It can be
-- about a person, such as the number of a student, so it is sealed.
ALTER TABLE payments.payment ADD filled_in bytea;
