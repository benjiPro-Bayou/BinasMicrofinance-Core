-- How often an address asked before anybody signed in. Two servers share it. An
-- address is kept only as a hash, and only for a day.

CREATE SCHEMA guard;
GRANT USAGE ON SCHEMA guard TO binas_app;

CREATE TABLE guard.asked (
    address bytea NOT NULL CHECK (length(address) = 32),
    at      timestamptz NOT NULL, -- the beginning of ten minutes
    times   integer NOT NULL DEFAULT 0 CHECK (times >= 0),
    refused integer NOT NULL DEFAULT 0 CHECK (refused >= 0),
    PRIMARY KEY (address, at)
);
CREATE INDEX asked_at ON guard.asked (at);
GRANT SELECT, INSERT, UPDATE (times, refused), DELETE ON guard.asked TO binas_app;
