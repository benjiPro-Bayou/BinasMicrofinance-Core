-- A message such as the receipt of a payment can be switched off: it then has
-- no way to go.
ALTER TABLE messages.rule DROP CONSTRAINT rule_first_check;
ALTER TABLE messages.rule ADD CONSTRAINT rule_first_check CHECK (first <@ ARRAY['sms', 'email'] AND (cardinality(first) > 0 OR second IS NULL));
