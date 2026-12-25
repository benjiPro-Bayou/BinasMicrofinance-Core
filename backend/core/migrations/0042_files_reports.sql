-- Piece 2J: reports that are kept lie in the same storage as photos and
-- papers, with a copy at the other site. The system makes them, so there is
-- no approval, and they are removed when their time is over.

ALTER TABLE files.file DROP CONSTRAINT file_type_check, DROP CONSTRAINT file_size_check, DROP CONSTRAINT file_check;
ALTER TABLE files.file
    ADD made boolean NOT NULL DEFAULT false, -- by the system, and not a paper of somebody
    ADD CONSTRAINT file_type CHECK (type IN ('image/jpeg', 'image/png', 'application/pdf')
        OR made AND type IN ('application/json', 'text/csv', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet')),
    ADD CONSTRAINT file_size CHECK (size BETWEEN 1 AND CASE WHEN made THEN 50331648 ELSE 10485760 END),
    ADD CONSTRAINT file_place CHECK ((record_type IS NULL) = (record_id IS NULL)
        AND (record_id IS NULL OR made) = (change_id IS NULL) AND (NOT made OR record_id IS NOT NULL));
GRANT INSERT (record_type, record_id, made) ON files.file TO binas_app;

CREATE OR REPLACE FUNCTION files.stays() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.record_type = OLD.record_type AND NEW.record_id IS NOT NULL THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' AND OLD.made THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'file % belongs to a record and stays there', OLD.id USING ERRCODE = 'insufficient_privilege';
END $$;
