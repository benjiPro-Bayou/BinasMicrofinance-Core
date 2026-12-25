-- The receipt says that a movement was cash. Only the counter takes it back.
ALTER TABLE loans.movement ADD COLUMN receipt text;
ALTER TABLE loans.movement ADD CONSTRAINT movement_cash CHECK (receipt IS NULL OR account_id IS NULL AND entry_id IS NOT NULL);
GRANT INSERT (receipt) ON loans.movement TO binas_app;
