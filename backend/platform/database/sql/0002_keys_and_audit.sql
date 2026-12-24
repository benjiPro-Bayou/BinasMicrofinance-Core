-- Data keys and the audit trail.

-- Keys that seal personal data. They are saved closed: only the Vault can open
-- them, so a copy of this database shows nothing.
CREATE TABLE platform.data_key (
    purpose text NOT NULL CHECK (purpose IN ('seal', 'search')),
    version integer NOT NULL CHECK (version > 0),
    closed  text NOT NULL CHECK (closed LIKE 'vault:v%'),
    made_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (purpose, version)
);
GRANT SELECT, INSERT (purpose, version, closed) ON platform.data_key TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.data_key
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- Who did what, when, with the values before and after. Only new lines are
-- accepted; nobody can change or delete one, administrators included.
CREATE TABLE platform.audit_line (
    id             uuid PRIMARY KEY DEFAULT uuidv7(),
    transaction_id xid8 NOT NULL DEFAULT pg_current_xact_id(),
    recorded_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- change: data changed. look: somebody opened hidden data or a report.
    -- refused: somebody tried what they may not do.
    kind           text NOT NULL CHECK (kind IN ('change', 'look', 'refused')),
    change_id      uuid REFERENCES platform.change,
    action         text NOT NULL CHECK (action ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    actor_kind     text NOT NULL CHECK (actor_kind IN ('user', 'client', 'program', 'system')),
    actor_id       uuid NOT NULL,
    office_id      uuid,
    -- Network address or phone the request came from.
    origin         text,
    record_type    text NOT NULL CHECK (record_type ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    record_id      uuid,
    old_values     jsonb CHECK (jsonb_typeof(old_values) = 'object'),
    new_values     jsonb CHECK (jsonb_typeof(new_values) = 'object'),
    CONSTRAINT change_has_its_change CHECK ((kind = 'change') = (change_id IS NOT NULL)),
    CONSTRAINT change_has_values CHECK (kind <> 'change' OR num_nonnulls(old_values, new_values) > 0)
) PARTITION BY RANGE (id);
CREATE INDEX audit_line_change ON platform.audit_line (change_id);
CREATE INDEX audit_line_record ON platform.audit_line (record_type, record_id, id);
CREATE INDEX audit_line_actor ON platform.audit_line (actor_id, id);
CREATE INDEX audit_line_order ON platform.audit_line (transaction_id);
GRANT SELECT ON platform.audit_line TO binas_app;
GRANT INSERT (kind, change_id, action, actor_kind, actor_id, office_id, origin, record_type, record_id, old_values, new_values)
    ON platform.audit_line TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON platform.audit_line
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON platform.audit_line
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- A change without an audit line cannot be saved. The number of a line starts
-- with its time, so only the newest part has to be searched.
CREATE FUNCTION platform.change_needs_audit() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM platform.audit_line
        WHERE change_id = NEW.id
          AND id >= platform.first_key_of(NEW.recorded_at - interval '1 hour')
    ) THEN
        RAISE EXCEPTION 'change % (%) has no audit line', NEW.id, NEW.action
            USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER needs_audit AFTER INSERT ON platform.change
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform.change_needs_audit();

-- Every minute the new lines are closed into a batch. A batch holds the hash
-- of its lines and the hash of the batch before it, and is signed by the
-- Vault. A line that is changed, removed or slipped in later no longer fits.
CREATE TABLE platform.audit_batch (
    number           bigint PRIMARY KEY CHECK (number > 0),
    from_transaction xid8 NOT NULL,           -- included
    to_transaction   xid8 NOT NULL,           -- not included
    lines            bigint NOT NULL CHECK (lines > 0),
    lines_hash       bytea NOT NULL CHECK (octet_length(lines_hash) = 32),
    previous_hash    bytea NOT NULL CHECK (octet_length(previous_hash) = 32),
    method           smallint NOT NULL,       -- how the hashes are calculated
    closed_at        timestamptz NOT NULL,
    hash             bytea NOT NULL CHECK (octet_length(hash) = 32),
    signature        text NOT NULL,
    CHECK (from_transaction < to_transaction)
);
CREATE INDEX audit_batch_closed ON platform.audit_batch (closed_at);
GRANT SELECT, INSERT ON platform.audit_batch TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.audit_batch
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- One line as text, always the same way. A new column needs a new method.
CREATE FUNCTION platform.audit_text_1(l platform.audit_line) RETURNS text
LANGUAGE sql STABLE SET timezone = 'UTC' SET datestyle = 'ISO' AS $$
    SELECT jsonb_build_array(l.id, l.transaction_id::text, l.recorded_at::text, l.kind, l.change_id, l.action,
        l.actor_kind, l.actor_id, l.office_id, l.origin, l.record_type, l.record_id, l.old_values, l.new_values)::text
$$;

CREATE FUNCTION platform.audit_lines_hash_1(from_transaction xid8, to_transaction xid8,
    OUT lines bigint, OUT lines_hash bytea)
LANGUAGE sql STABLE AS $$
    SELECT count(*),
           sha256(coalesce(string_agg(sha256(convert_to(platform.audit_text_1(l), 'UTF8')), ''::bytea ORDER BY l.id), ''::bytea))
    FROM platform.audit_line l
    WHERE l.transaction_id >= $1 AND l.transaction_id < $2
$$;

-- The copy of each day in storage that cannot be overwritten.
CREATE TABLE platform.audit_copy (
    day          date PRIMARY KEY,
    first_batch  bigint NOT NULL REFERENCES platform.audit_batch,
    last_batch   bigint NOT NULL REFERENCES platform.audit_batch,
    lines        bigint NOT NULL,
    object       text NOT NULL,
    version      text NOT NULL,
    sha256       bytea NOT NULL CHECK (octet_length(sha256) = 32),
    locked_until timestamptz NOT NULL,
    copied_at    timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT (day, first_batch, last_batch, lines, object, version, sha256, locked_until) ON platform.audit_copy TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.audit_copy
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- The daily check and what it found.
CREATE TABLE platform.audit_check (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_batch bigint NOT NULL,
    lines      bigint NOT NULL,
    problems   jsonb NOT NULL CHECK (jsonb_typeof(problems) = 'array'),
    tries      jsonb NOT NULL CHECK (jsonb_typeof(tries) = 'array')
);
GRANT SELECT, INSERT (last_batch, lines, problems, tries) ON platform.audit_check TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.audit_check
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- How long records are kept. The law sets the least; nobody can go below it.
-- The FATF standard asks for at least five years for transactions and identity
-- records, so that is the least for the records of changes.
ALTER TABLE platform.split_table ADD COLUMN least_days integer NOT NULL DEFAULT 0 CHECK (least_days >= 0),
    ADD CONSTRAINT keep_at_least CHECK (keep_days >= least_days);
UPDATE platform.split_table SET least_days = 90 WHERE name = 'platform.request';
UPDATE platform.split_table SET least_days = 1827 WHERE name IN ('platform.change', 'platform.event');
INSERT INTO platform.split_table (name, period, keep_days, least_days)
    VALUES ('platform.audit_line', 'month', NULL, 1827);
SELECT platform.add_parts(120);

-- Removes the parts whose last day is past the time to keep them. It is the
-- only way to remove such records, and it cannot be told a shorter time.
CREATE FUNCTION platform.remove_old_parts() RETURNS SETOF text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    part record;
BEGIN
    PERFORM pg_advisory_xact_lock(7310002);
    FOR part IN
        SELECT c.oid::regclass::text AS name
        FROM platform.split_table t
        JOIN pg_inherits i ON i.inhparent = to_regclass(t.name)
        JOIN pg_class c ON c.oid = i.inhrelid
        WHERE t.keep_days IS NOT NULL
          AND to_date(right(c.relname, 8), 'YYYYMMDD') + ('1 ' || t.period)::interval
              + make_interval(days => greatest(t.keep_days, t.least_days)) < now()
        ORDER BY 1
    LOOP
        EXECUTE format('DROP TABLE %s', part.name);
        RETURN NEXT part.name;
    END LOOP;
END $$;
REVOKE ALL ON FUNCTION platform.remove_old_parts() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.remove_old_parts() TO binas_app;

-- Work on the server itself, such as a new data key, has no screen and no
-- approval. It is recorded like every other change.
ALTER TABLE platform.change DROP CONSTRAINT change_no_approval_reason_check,
    ADD CONSTRAINT change_no_approval_reason_check
    CHECK (no_approval_reason IN ('installation', 'server_work', 'approvals_not_built'));
