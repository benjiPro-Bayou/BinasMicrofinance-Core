-- Piece 3A, second part: a partner starts and stops, and its tests.

-- When real payments go through a partner. Settings say how, this says whether.
CREATE TABLE partners.run (
    partner_id       uuid PRIMARY KEY REFERENCES partners.partner,
    version          integer NOT NULL CHECK (version > 0),
    starts_at        timestamptz NOT NULL,
    stopped_at       timestamptz,
    stop_reason      text CHECK (length(stop_reason) BETWEEN 1 AND 300),
    services_stopped text[] NOT NULL DEFAULT '{}',   -- by themselves, after failures
    change_id        uuid NOT NULL REFERENCES platform.change,
    CHECK ((stopped_at IS NULL) = (stop_reason IS NULL))
);
GRANT SELECT, INSERT, UPDATE (version, starts_at, stopped_at, stop_reason, services_stopped, change_id) ON partners.run TO binas_app;

-- The last run of each test. The print belongs to the connection and services
-- that were tested, so after a change of these the tests begin again.
CREATE TABLE partners.test (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    print      bytea NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('name_check', 'accepted', 'refused', 'no_answer')),
    ok         boolean NOT NULL,
    what       text NOT NULL CHECK (length(what) <= 300),
    ran_at     timestamptz NOT NULL DEFAULT now(),
    user_id    uuid NOT NULL,
    PRIMARY KEY (partner_id, print, kind)
);
GRANT SELECT, INSERT, UPDATE (ok, what, ran_at, user_id) ON partners.test TO binas_app;

-- Failures of a service without one clear answer between them.
CREATE TABLE partners.failures (
    partner_id uuid NOT NULL REFERENCES partners.partner,
    service    text NOT NULL,
    in_a_row   integer NOT NULL CHECK (in_a_row >= 0),
    PRIMARY KEY (partner_id, service)
);
GRANT SELECT, INSERT, UPDATE (in_a_row) ON partners.failures TO binas_app;
