-- Piece 3K: a message that is one of many. It is never tried again when nobody
-- knows whether the company took it, so nobody gets it twice.
ALTER TABLE delivery.sending ADD COLUMN bulk_id uuid, ADD COLUMN taken boolean NOT NULL DEFAULT false;
CREATE INDEX sending_bulk ON delivery.sending (bulk_id, connection, state) WHERE bulk_id IS NOT NULL;
GRANT UPDATE (taken) ON delivery.sending TO binas_app;
