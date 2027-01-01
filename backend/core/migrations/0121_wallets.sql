-- Piece 3I: the money that is held for all mobile wallets. A wallet itself is a
-- savings account; here stands on which account its money lies, and whether
-- the two were the same at the end of each day.

CREATE SCHEMA wallets;
GRANT USAGE ON SCHEMA wallets TO binas_app;

CREATE TABLE wallets.cover (
    currency  text PRIMARY KEY CHECK (currency ~ '^[A-Z]{3}$'),
    held_id   uuid NOT NULL,       -- of ledger.account
    own_id    uuid NOT NULL CHECK (own_id <> held_id),
    automatic boolean NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change,
    version   int NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON wallets.cover TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON wallets.cover FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE wallets.day (
    currency text NOT NULL,
    day      date NOT NULL,
    wallets  bigint NOT NULL,
    total    numeric(30, 6) NOT NULL,
    held     numeric(30, 6),          -- nothing: nobody has said where it lies
    moved    numeric(30, 6),          -- what the night booked by itself
    PRIMARY KEY (currency, day)
);
GRANT SELECT, INSERT ON wallets.day TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON wallets.day FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
