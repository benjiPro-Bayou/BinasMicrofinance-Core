-- The base every program of Binas Core has in its own database.
--
-- Two kinds of database users exist. The owner runs these files and nothing
-- else. The program itself is a member of binas_app and has only the rights
-- that are granted here, so an error in the program cannot rewrite history.

CREATE SCHEMA platform;
GRANT USAGE ON SCHEMA platform TO binas_app;

-- An exact amount. A plain numeric(24,6) column would round silently; this
-- refuses instead. NaN and infinity fail the size check.
CREATE DOMAIN platform.amount AS numeric
    CHECK (abs(VALUE) < 1000000000000000000 AND VALUE = trunc(VALUE, 6));

CREATE FUNCTION platform.refuse_rewrite() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '%.% only accepts new rows; % is refused',
        TG_TABLE_SCHEMA, TG_TABLE_NAME, TG_OP
        USING ERRCODE = 'insufficient_privilege';
END $$;

-- Whose database this is and which copy. A program that is started with other
-- settings refuses to run, so a test program can never open live data.
CREATE TABLE platform.installation (
    only_row     boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    program      text NOT NULL,
    institution  text NOT NULL CHECK (institution ~ '^[a-z][a-z0-9-]{1,30}$'),
    environment  text NOT NULL CHECK (environment IN ('dev', 'test', 'training', 'live')),
    installed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT ON platform.installation TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.installation
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- Large tables are split by week or month on their key. A key is a UUID of
-- version 7: it starts with the time, so keys grow with time, the key alone
-- stays unique over all parts, and other tables can refer to it.
CREATE TABLE platform.split_table (
    name      text PRIMARY KEY,
    period    text NOT NULL CHECK (period IN ('week', 'month')),
    -- Days after which a part may be removed. Empty means: kept for ever.
    keep_days integer CHECK (keep_days > 0)
);
GRANT SELECT ON platform.split_table TO binas_app;

CREATE FUNCTION platform.first_key_of(moment timestamptz) RETURNS uuid
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT (lpad(to_hex(floor(extract(epoch FROM moment) * 1000)::bigint), 12, '0')
            || '00000000000000000000')::uuid
$$;

-- Makes the parts from 40 days ago up to some days ahead and gives back how
-- many were missing. Runs at every release and later with the day end.
CREATE FUNCTION platform.add_parts(days_ahead integer) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    split record;
    first_day timestamp;
    next_day timestamp;
    part text;
    made integer := 0;
BEGIN
    IF days_ahead NOT BETWEEN 14 AND 400 THEN
        RAISE EXCEPTION 'days ahead must be from 14 to 400';
    END IF;
    PERFORM pg_advisory_xact_lock(7310002);
    FOR split IN SELECT name, period FROM platform.split_table ORDER BY name LOOP
        first_day := date_trunc(split.period, (now() AT TIME ZONE 'UTC') - interval '40 days');
        WHILE first_day <= (now() AT TIME ZONE 'UTC') + make_interval(days => days_ahead) LOOP
            next_day := first_day + ('1 ' || split.period)::interval;
            part := split.name || to_char(first_day, '"_"YYYYMMDD');
            IF to_regclass(part) IS NULL THEN
                EXECUTE format('CREATE TABLE %s PARTITION OF %s FOR VALUES FROM (%L) TO (%L)', part, split.name,
                    platform.first_key_of(first_day AT TIME ZONE 'UTC'),
                    platform.first_key_of(next_day AT TIME ZONE 'UTC'));
                made := made + 1;
            END IF;
            first_day := next_day;
        END LOOP;
    END LOOP;
    RETURN made;
END $$;
REVOKE ALL ON FUNCTION platform.add_parts(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.add_parts(integer) TO binas_app;

-- How many later parts each split table still has. Fewer than two is an alert:
-- without a part for today, nothing can be saved.
CREATE VIEW platform.parts_left AS
SELECT t.name,
       count(i.inhrelid) FILTER (WHERE to_date(right(c.relname, 8), 'YYYYMMDD') > (now() AT TIME ZONE 'UTC')::date)::integer AS later_parts
FROM platform.split_table t
LEFT JOIN pg_inherits i ON i.inhparent = to_regclass(t.name)
LEFT JOIN pg_class c ON c.oid = i.inhrelid
GROUP BY t.name;
GRANT SELECT ON platform.parts_left TO binas_app;

-- One row for every change of data, saved in the same transaction as the
-- change itself. It keeps the real time and the business date apart, and it
-- names the approval, or says why there is none.
CREATE TABLE platform.change (
    id                 uuid PRIMARY KEY DEFAULT uuidv7(),
    request_number     uuid NOT NULL,
    action             text NOT NULL CHECK (action ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    actor_kind         text NOT NULL CHECK (actor_kind IN ('user', 'client', 'program', 'system')),
    actor_id           uuid NOT NULL,
    business_date      date NOT NULL,
    recorded_at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    approval_id        uuid,
    no_approval_reason text CHECK (no_approval_reason IN (
        'installation',
        -- Used until approvals exist (piece 1H), which removes it from this list.
        'approvals_not_built'
    )),
    CONSTRAINT approval_or_reason CHECK (num_nonnulls(approval_id, no_approval_reason) = 1)
) PARTITION BY RANGE (id);
INSERT INTO platform.split_table VALUES ('platform.change', 'month', NULL);
GRANT SELECT ON platform.change TO binas_app;
-- The program may not choose the number or the time of a change.
GRANT INSERT (request_number, action, actor_kind, actor_id, business_date, approval_id, no_approval_reason)
    ON platform.change TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON platform.change
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_truncate BEFORE TRUNCATE ON platform.change
    FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_rewrite();

-- Protection against doing something twice. The same request sent again finds
-- its row and gets the first answer. The answer holds record numbers and
-- amounts, never personal data.
--
-- Rows go after three months. That is safe because a request number carries
-- its own time, and a number older than 35 days is refused before this table
-- is read.
CREATE TABLE platform.request (
    number        uuid NOT NULL CHECK (uuid_extract_version(number) = 7),
    actor_kind    text NOT NULL,
    actor_id      uuid NOT NULL,
    fingerprint   bytea NOT NULL CHECK (octet_length(fingerprint) = 32),
    change_id     uuid REFERENCES platform.change,
    answer_status smallint CHECK (answer_status BETWEEN 200 AND 299),
    answer_body   text,
    CONSTRAINT answer_complete CHECK (num_nonnulls(change_id, answer_status, answer_body) IN (0, 3)),
    PRIMARY KEY (number, actor_kind, actor_id)
) PARTITION BY RANGE (number);
INSERT INTO platform.split_table VALUES ('platform.request', 'week', 90);
GRANT SELECT ON platform.request TO binas_app;
GRANT INSERT (number, actor_kind, actor_id, fingerprint) ON platform.request TO binas_app;
GRANT UPDATE (change_id, answer_status, answer_body) ON platform.request TO binas_app;

CREATE FUNCTION platform.answer_once() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.answer_status IS NOT NULL THEN
        RAISE EXCEPTION 'request % already has its answer', OLD.number
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER answer_once BEFORE UPDATE ON platform.request
    FOR EACH ROW EXECUTE FUNCTION platform.answer_once();

-- Events for other modules and programs, saved together with the change.
-- transaction_id makes safe reading possible: positions are given out before
-- a transaction is saved, so a reader that only looked at the position could
-- step over an event that is saved a moment later.
CREATE TABLE platform.event (
    id             uuid PRIMARY KEY DEFAULT uuidv7(),
    transaction_id xid8 NOT NULL DEFAULT pg_current_xact_id(),
    position       bigint GENERATED ALWAYS AS IDENTITY,
    type           text NOT NULL CHECK (type ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    version        smallint NOT NULL CHECK (version > 0),
    change_id      uuid NOT NULL REFERENCES platform.change,
    business_date  date NOT NULL,
    recorded_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    payload        jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object')
) PARTITION BY RANGE (id);
CREATE INDEX event_order ON platform.event (transaction_id, position);
INSERT INTO platform.split_table VALUES ('platform.event', 'week', NULL);
GRANT SELECT ON platform.event TO binas_app;
GRANT INSERT (type, version, change_id, business_date, payload) ON platform.event TO binas_app;

SELECT platform.add_parts(120);
