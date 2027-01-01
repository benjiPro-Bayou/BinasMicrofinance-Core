-- What a client chose for the own app, and what the app shows before the sign in.

CREATE SCHEMA settings;
GRANT USAGE ON SCHEMA settings TO binas_app;

CREATE TABLE settings.client (
    client_id    uuid PRIMARY KEY,
    language     text CHECK (language ~ '^[a-z]{2,3}$'),
    look         text CHECK (look IN ('fancy', 'light')),
    hide_amounts boolean,
    changed_at   timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT, UPDATE ON settings.client TO binas_app;

-- The last answer of the core, so that the app starts while the core is away.
CREATE TABLE settings.start (
    one     boolean PRIMARY KEY DEFAULT true CHECK (one),
    content jsonb NOT NULL,
    told_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT, UPDATE ON settings.start TO binas_app;
