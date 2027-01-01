-- Piece 3H: apps of other companies that open inside the client app. They are
-- made elsewhere. Here stands who they are, and what each client lets them know.

CREATE SCHEMA miniapps;
GRANT USAGE ON SCHEMA miniapps TO binas_app;

CREATE TABLE miniapps.app (
    id         uuid PRIMARY KEY,
    partner_id uuid NOT NULL,        -- who gets the money
    names      jsonb NOT NULL,       -- by language
    texts      jsonb NOT NULL,
    icon       text NOT NULL,
    address    text NOT NULL,
    category   text NOT NULL,
    asks       text[] NOT NULL CHECK (asks <@ ARRAY['name', 'phone']),
    position   int NOT NULL,
    active     boolean NOT NULL,
    stopped_why text CHECK (stopped_why IS NULL OR NOT active),
    change_id  uuid NOT NULL REFERENCES platform.change,
    version    int NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON miniapps.app TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON miniapps.app FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- The company knows a client only by this code, and every mini app has another.
CREATE TABLE miniapps.person (
    app_id     uuid NOT NULL REFERENCES miniapps.app,
    client_id  uuid NOT NULL,
    code       uuid NOT NULL CONSTRAINT person_code UNIQUE DEFAULT gen_random_uuid(),
    asked      text[] NOT NULL DEFAULT '{}', -- what the client was asked for
    shares     text[] NOT NULL DEFAULT '{}' CHECK (shares <@ asked),
    decided_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (app_id, client_id)
);
CREATE INDEX person_client ON miniapps.person (client_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON miniapps.person TO binas_app;

-- A ticket stands in the address of the page. Only the company can change it
-- into a code, with its own key, and only for some minutes.
CREATE TABLE miniapps.ticket (
    print     bytea PRIMARY KEY,
    app_id    uuid NOT NULL REFERENCES miniapps.app,
    client_id uuid NOT NULL,
    ends_at   timestamptz NOT NULL
);
CREATE INDEX ticket_end ON miniapps.ticket (ends_at);
GRANT SELECT, INSERT, DELETE ON miniapps.ticket TO binas_app;
