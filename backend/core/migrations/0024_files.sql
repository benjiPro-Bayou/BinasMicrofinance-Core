-- Piece 2B: photos and papers. The content is sealed and lies in the file
-- storage; here is what it is and where it belongs.

CREATE SCHEMA files;
GRANT USAGE ON SCHEMA files TO binas_app;

CREATE TABLE files.file (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    type        text NOT NULL CHECK (type IN ('image/jpeg', 'image/png', 'application/pdf')),
    size        integer NOT NULL CHECK (size BETWEEN 1 AND 10485760),
    hash        bytea NOT NULL CHECK (length(hash) = 32), -- of the content as it came
    user_id     uuid NOT NULL,
    uploaded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- Nothing here: no form that names it was approved yet.
    record_type text,
    record_id   uuid,
    change_id   uuid REFERENCES platform.change,
    -- Nothing here: it is not known to lie at both sites yet.
    copied_at   timestamptz,
    CHECK ((record_type IS NULL) = (record_id IS NULL) AND (record_id IS NULL) = (change_id IS NULL))
);
CREATE INDEX file_record ON files.file (record_id) WHERE record_id IS NOT NULL;
CREATE INDEX file_loose ON files.file (user_id, uploaded_at) WHERE record_id IS NULL;
CREATE INDEX file_old ON files.file (uploaded_at) WHERE record_id IS NULL;
CREATE INDEX file_to_copy ON files.file (id) WHERE copied_at IS NULL;
GRANT SELECT, INSERT (id, name, type, size, hash, user_id), UPDATE (record_type, record_id, change_id, copied_at), DELETE ON files.file TO binas_app;

-- A paper of a record stays. When two records are joined, it goes with them.
CREATE FUNCTION files.stays() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.record_type = OLD.record_type AND NEW.record_id IS NOT NULL THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'file % belongs to a record and stays there', OLD.id USING ERRCODE = 'insufficient_privilege';
END $$;
CREATE TRIGGER stays BEFORE UPDATE OR DELETE ON files.file FOR EACH ROW WHEN (OLD.record_id IS NOT NULL) EXECUTE FUNCTION files.stays();
