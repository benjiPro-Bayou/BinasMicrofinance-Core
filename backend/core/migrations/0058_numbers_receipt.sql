-- Piece 2F: a receipt number is never used twice, also after its format was
-- changed.
CREATE TABLE numbers.receipt (
    number    text CONSTRAINT receipt_once PRIMARY KEY,
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT ON numbers.receipt TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON numbers.receipt FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
