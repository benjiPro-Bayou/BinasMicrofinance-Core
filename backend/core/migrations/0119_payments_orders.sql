-- Piece 3H: an order of a company, sent by its server before the client pays.
-- So the amount never comes out of a page. It is never changed.
CREATE TABLE payments.company_order (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    number     text NOT NULL CHECK (number ~ '^[A-Za-z0-9._-]{1,40}$'),
    amount     platform.amount NOT NULL CHECK (amount > 0),
    text       text NOT NULL CHECK (length(text) BETWEEN 1 AND 100),
    person     uuid,                 -- the only one who may pay it
    came_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    ends_at    timestamptz NOT NULL,
    minutes    int NOT NULL,
    PRIMARY KEY (partner_id, number)
);
GRANT SELECT, INSERT ON payments.company_order TO binas_app;
CREATE TRIGGER refuse_change BEFORE UPDATE OR DELETE ON payments.company_order FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
