-- Piece 3I: money that only comes back to a client, such as a payment that did
-- not arrive. It is no income of the client.
ALTER TABLE accounts.movement ADD COLUMN owed boolean NOT NULL DEFAULT false;
GRANT INSERT (owed) ON accounts.movement TO binas_app;
