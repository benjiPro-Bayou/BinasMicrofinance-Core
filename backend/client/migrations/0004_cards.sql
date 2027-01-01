-- Piece 3G: how a client arranged the own accounts. Only the client sees it:
-- it is never sent to the core, so no screen and no report of the staff can
-- have it. The names are kept closed.

CREATE SCHEMA cards;
GRANT USAGE ON SCHEMA cards TO binas_app;

CREATE TABLE cards.card (
    client_id  uuid NOT NULL,
    account_id uuid NOT NULL,
    place      integer NOT NULL,
    name       bytea,
    color      text,
    hidden     boolean NOT NULL DEFAULT false,
    pays       boolean NOT NULL DEFAULT true,
    PRIMARY KEY (client_id, account_id)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON cards.card TO binas_app;

-- The account that pays by itself. Without one the app asks each time.
CREATE TABLE cards.chosen (
    client_id  uuid PRIMARY KEY,
    account_id uuid,
    lost       boolean NOT NULL DEFAULT false, -- it cannot pay any more, and the client did not choose another one yet
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (NOT (lost AND account_id IS NOT NULL))
);
GRANT SELECT, INSERT, UPDATE ON cards.chosen TO binas_app;
