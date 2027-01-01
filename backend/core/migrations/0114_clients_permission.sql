-- Piece 3F: for what a client lets us use the own data. Every yes and no stays,
-- so it can be shown what counted on a day. Without a row it is a no.
CREATE TABLE clients.permission (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id uuid NOT NULL,
    what      text NOT NULL CHECK (what IN ('offers', 'bureau', 'partners')),
    given     boolean NOT NULL,
    on_day    date NOT NULL,
    at        timestamptz NOT NULL DEFAULT now(),
    change_id uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX permission_client ON clients.permission (client_id, what, id DESC);
GRANT SELECT, INSERT (client_id, what, given, on_day, change_id), UPDATE (client_id) ON clients.permission TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON clients.permission FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
