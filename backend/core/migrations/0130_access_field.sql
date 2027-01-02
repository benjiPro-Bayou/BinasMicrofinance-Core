-- Piece 3L: sessions of the field app. They come through an own entry, belong to
-- a phone of a member of staff, and open nothing in the portals.
ALTER TABLE access.session ADD COLUMN field boolean NOT NULL DEFAULT false,
    ADD COLUMN phone_id uuid,
    ADD COLUMN by_key boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT session_field CHECK (field OR phone_id IS NULL AND NOT by_key);
CREATE INDEX session_phone ON access.session (phone_id) WHERE ended_at IS NULL AND phone_id IS NOT NULL;
GRANT UPDATE (phone_id, by_key) ON access.session TO binas_app;
