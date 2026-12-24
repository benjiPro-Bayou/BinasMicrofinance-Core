-- Piece 2B: what clients can give as security for a loan. Which loans it
-- covers comes with the loans (2E).

CREATE SCHEMA collateral;
GRANT USAGE ON SCHEMA collateral TO binas_app;

CREATE TABLE collateral.item (
    id            uuid PRIMARY KEY,
    client_id     uuid NOT NULL,
    type_id       uuid NOT NULL,          -- says the unit, the currency and the price of today
    name          text NOT NULL,
    quantity      numeric(21, 6) NOT NULL CHECK (quantity > 0),
    valued_at     numeric(24, 6) CHECK (valued_at >= 0), -- by somebody, instead of the price
    valued_on     date,
    value_until   date CHECK (value_until >= valued_on),
    insurance     text,
    insured_until date,
    note          text,
    files         uuid[] NOT NULL,        -- of the client
    status        text NOT NULL CHECK (status IN ('here', 'gone')),
    reason        text,                   -- why it is gone
    added_on      date NOT NULL,
    version       integer NOT NULL,
    change_id     uuid NOT NULL REFERENCES platform.change,
    CHECK ((valued_at IS NULL) = (valued_on IS NULL)),
    CHECK ((status = 'gone') = (reason IS NOT NULL))
);
CREATE INDEX item_client ON collateral.item (client_id, id);

GRANT SELECT, INSERT, UPDATE (client_id, type_id, name, quantity, valued_at, valued_on, value_until, insurance, insured_until, note, files, status, reason, version, change_id) ON collateral.item TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON collateral.item FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
