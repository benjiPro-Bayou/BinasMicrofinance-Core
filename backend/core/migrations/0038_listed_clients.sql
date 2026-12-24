-- The compliance office confirmed that this client is on a list that keeps
-- people out. Who was active already stays it, with a high risk.
ALTER TABLE clients.client ADD COLUMN listed boolean NOT NULL DEFAULT false;
GRANT UPDATE (listed) ON clients.client TO binas_app;

-- A wrong answer about a name is corrected by another one, which is a change
-- of its own. The question is never open again.
CREATE OR REPLACE FUNCTION watch.decided_stays() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF (NEW.state, NEW.reason, NEW.change_id) IS DISTINCT FROM (OLD.state, OLD.reason, OLD.change_id) AND (NEW.state = 'open' OR NEW.change_id IS NOT DISTINCT FROM OLD.change_id) THEN
        RAISE EXCEPTION 'this name was looked at already' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
