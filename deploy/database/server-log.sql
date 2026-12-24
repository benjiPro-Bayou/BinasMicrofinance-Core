-- Runs once in each database, as the administrator of the database server.
--
-- An attempt that the database refuses is undone completely, so no table can
-- keep it. The server writes it to its own log. This function shows the daily
-- check the refused attempts of this database, and nothing else from the log.
-- Needs: logging_collector = on, log_destination = jsonlog.
CREATE SCHEMA server_log;
GRANT USAGE ON SCHEMA server_log TO binas_app;

CREATE FUNCTION server_log.refused_tries(since timestamptz)
RETURNS TABLE (tried_at timestamptz, user_name text, message text)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp SET timezone = 'UTC' AS $$
    SELECT (l ->> 'timestamp')::timestamptz, l ->> 'user', left(l ->> 'message', 300)
    FROM pg_ls_logdir() f,
         regexp_split_to_table(pg_read_file(current_setting('log_directory') || '/' || f.name, 0, 200000000, true), '\n') AS t(line),
         LATERAL (SELECT CASE WHEN line LIKE '{%}' THEN line::jsonb END) AS j(l)
    WHERE f.name LIKE '%.json' AND f.modification >= $1
      AND l ->> 'state_code' = '42501'
      AND l ->> 'dbname' = current_database()
      AND l ->> 'message' ~ '(audit_|change|request|installation|data_key|split_table|only accepts new rows)'
      AND (l ->> 'timestamp')::timestamptz >= $1
    ORDER BY 1
    LIMIT 1000
$$;
REVOKE ALL ON FUNCTION server_log.refused_tries(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION server_log.refused_tries(timestamptz) TO binas_app;
