-- Piece 1L: the day end moves the business date, one day at a time. No screen
-- and no command can set it.

GRANT UPDATE (date, change_id) ON organisation.business_date TO binas_app;

CREATE FUNCTION organisation.next_day_only() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NEW.date <> OLD.date + 1 OR NEW.only_row <> OLD.only_row THEN
        RAISE EXCEPTION 'the business date moves one day at a time' USING ERRCODE = 'check_violation', CONSTRAINT = 'business_date_next';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER next_day_only BEFORE UPDATE ON organisation.business_date
    FOR EACH ROW EXECUTE FUNCTION organisation.next_day_only();
