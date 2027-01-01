-- Piece 3G: for what a client spent money. Only the client sees it. What was
-- spent is never stored: it is added up from the payments in the core.

CREATE SCHEMA budgets;
GRANT USAGE ON SCHEMA budgets TO binas_app;

-- A row is there when the client said for what a payment was.
CREATE TABLE budgets.payment (
    payment_id uuid PRIMARY KEY,
    client_id  uuid NOT NULL,
    category   text NOT NULL,
    place_id   uuid, -- the biller, so that the next bill there starts with the same
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ON budgets.payment (client_id, place_id, changed_at DESC) WHERE place_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE ON budgets.payment TO binas_app;

-- The limits from a month on. An older month keeps the limit that it had.
CREATE TABLE budgets.budget (
    client_id uuid NOT NULL,
    category  text NOT NULL,
    month     text NOT NULL CHECK (month ~ '^[0-9]{4}-[0-9]{2}$'),
    most      numeric(19, 4) CHECK (most > 0), -- empty: no limit from here on
    level     integer NOT NULL DEFAULT 80 CHECK (level IN (50, 80, 90)),
    repeats   boolean NOT NULL DEFAULT true,
    PRIMARY KEY (client_id, category, month)
);
GRANT SELECT, INSERT, UPDATE ON budgets.budget TO binas_app;

-- Each level is told once in a month.
CREATE TABLE budgets.told (
    client_id   uuid NOT NULL,
    category    text NOT NULL,
    month       text NOT NULL,
    level       integer NOT NULL,
    reached_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    taken_until timestamptz NOT NULL DEFAULT '-infinity', -- somebody is telling it now
    sent_at     timestamptz, -- empty while the core did not take it
    PRIMARY KEY (client_id, category, month, level)
);
CREATE INDEX ON budgets.told (client_id) WHERE sent_at IS NULL;
GRANT SELECT, INSERT, UPDATE ON budgets.told TO binas_app;
