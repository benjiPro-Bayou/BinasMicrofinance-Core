-- Piece 2E, the second half: payments of loans.

-- The client agreed that each payment is taken from the savings account on its
-- day.
ALTER TABLE loans.account ADD COLUMN automatic boolean NOT NULL DEFAULT false;
CREATE INDEX account_takes ON loans.account (office_id, id) WHERE status = 'active' AND automatic AND owed > 0;
CREATE INDEX account_gives ON loans.account (office_id, id) WHERE status = 'closed' AND held > 0;
GRANT UPDATE (automatic) ON loans.account TO binas_app;

-- return: money that was too much goes back to the client.
ALTER TABLE loans.event DROP CONSTRAINT event_kind_check;
ALTER TABLE loans.event ADD CONSTRAINT event_kind_check CHECK (kind IN ('pay', 'close', 'change', 'charge', 'waive', 'excuse', 'return'));
ALTER TABLE loans.event ADD COLUMN movement_id uuid;
CREATE INDEX event_movement ON loans.event (movement_id) WHERE movement_id IS NOT NULL;
GRANT INSERT (movement_id) ON loans.event TO binas_app;

-- What a movement booked, and where, so that it can be taken back exactly. A
-- waiver of a loan whose income is only what is paid books nothing.
ALTER TABLE loans.movement ALTER COLUMN entry_id DROP NOT NULL;
ALTER TABLE loans.movement ADD COLUMN books jsonb;
ALTER TABLE loans.movement ADD COLUMN office_id uuid;
GRANT INSERT (books, office_id) ON loans.movement TO binas_app;
