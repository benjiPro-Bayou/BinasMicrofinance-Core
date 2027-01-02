-- Piece 3L: sheets that the field app fills, and cash that the officer paid out
-- to clients from what was collected. The teller counts the rest.
ALTER TABLE collections.sheet ADD COLUMN field boolean NOT NULL DEFAULT false,
    ADD COLUMN paid_out platform.amount NOT NULL DEFAULT 0,
    ADD CONSTRAINT sheet_paid_out CHECK (paid_out >= 0 AND paid_out <= loans + savings AND (field OR paid_out = 0));
GRANT UPDATE (paid_out) ON collections.sheet TO binas_app;
