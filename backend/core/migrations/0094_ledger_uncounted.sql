-- What is not counted yet is a few seconds of entries. The view asked for them
-- by the number of the transaction, but nobody can guess beforehand how few
-- they are, so the database read every line that an account ever had. Now the
-- entries come first, through their index, and their lines after them.
CREATE FUNCTION ledger.uncounted_entries() RETURNS TABLE (id uuid, year_end boolean)
LANGUAGE sql STABLE SECURITY DEFINER PARALLEL RESTRICTED ROWS 1000 SET search_path = pg_catalog, pg_temp SET enable_seqscan = off AS $$
    SELECT e.id, e.kind = 'year_end' FROM ledger.entry e WHERE e.transaction_id >= (SELECT until FROM ledger.counted)
$$;
REVOKE ALL ON FUNCTION ledger.uncounted_entries() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ledger.uncounted_entries() TO binas_app, binas_report;

CREATE OR REPLACE VIEW ledger.uncounted AS
    SELECT l.*, e.year_end FROM ledger.uncounted_entries() e JOIN ledger.line l ON l.entry_id = e.id;
