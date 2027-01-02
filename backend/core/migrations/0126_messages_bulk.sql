-- Piece 3K: a message that is one of many carries the number of the whole, so
-- it can be held back and counted.
ALTER TABLE messages.outgoing ADD COLUMN bulk_id uuid;
GRANT INSERT (bulk_id) ON messages.outgoing TO binas_app;
ALTER TABLE messages.inbox ADD COLUMN bulk_id uuid;
CREATE INDEX inbox_bulk ON messages.inbox (bulk_id) INCLUDE (read_at) WHERE bulk_id IS NOT NULL;
GRANT INSERT (bulk_id) ON messages.inbox TO binas_app;
