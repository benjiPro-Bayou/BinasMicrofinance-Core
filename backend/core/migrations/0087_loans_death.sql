-- The client of a loan died: from this day nothing is added to it, until
-- somebody agrees to new terms.
ALTER TABLE loans.event DROP CONSTRAINT event_kind_check;
ALTER TABLE loans.event ADD CONSTRAINT event_kind_check CHECK (kind IN ('pay', 'close', 'change', 'charge', 'waive', 'excuse', 'return', 'stop'));
ALTER TABLE loans.account ADD COLUMN stopped_on date;
GRANT UPDATE (stopped_on) ON loans.account TO binas_app;
