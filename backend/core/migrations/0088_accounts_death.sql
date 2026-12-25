-- An owner of the account died. No money goes out and no charge is taken until
-- the family gets the money or another owner goes on.
ALTER TABLE accounts.stop DROP CONSTRAINT stop_source_check;
ALTER TABLE accounts.stop ADD CONSTRAINT stop_source_check CHECK (source IN ('client', 'order', 'payment', 'loan', 'system', 'death'));
