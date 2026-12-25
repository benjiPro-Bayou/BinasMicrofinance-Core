-- Piece 2K, the second part: large cash for the authority, and payments that
-- wait for the compliance office before any money leaves. The database keeps:
--   * one report for each client, currency and day;
--   * every file that was made for the authority, with what it said then;
--   * a payment that was let go is booked once.

ALTER TABLE monitoring.rule DROP CONSTRAINT rule_rule_check, DROP CONSTRAINT rule_check, DROP CONSTRAINT rule_check1;
ALTER TABLE monitoring.rule
    ADD CONSTRAINT rule_known CHECK (rule IN ('unusual', 'many_small', 'in_and_out', 'slept', 'large_cash', 'hold_new', 'hold_fast', 'hold_slept', 'hold_sent')),
    ADD CONSTRAINT rule_percent CHECK ((percent IS NOT NULL) = (rule IN ('many_small', 'in_and_out', 'hold_fast'))),
    ADD CONSTRAINT rule_times CHECK ((times IS NOT NULL) = (rule IN ('unusual', 'many_small')));

CREATE TABLE monitoring.large (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id uuid NOT NULL,
    office_id uuid NOT NULL,
    currency  text NOT NULL,
    on_day    date NOT NULL,
    cash_in   numeric NOT NULL,
    cash_out  numeric NOT NULL,
    due_on    date NOT NULL,
    late_told date,
    -- open: facts are missing or old. ready: the file can be sent. dropped: a
    -- payment was taken back, so that nothing has to be told.
    state     text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'ready', 'sent', 'dropped')),
    version   integer NOT NULL DEFAULT 1,
    change_id uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT large_once UNIQUE (client_id, currency, on_day)
);
CREATE INDEX large_due ON monitoring.large (due_on, id) WHERE state IN ('open', 'ready');
GRANT SELECT, INSERT, UPDATE (client_id, office_id, cash_in, cash_out, late_told, state, version, change_id) ON monitoring.large TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON monitoring.large FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

CREATE TABLE monitoring.large_file (
    large_id   uuid NOT NULL REFERENCES monitoring.large,
    number     integer NOT NULL CHECK (number > 0),
    origin     text NOT NULL CHECK (length(origin) BETWEEN 1 AND 500),  -- where the money comes from
    purpose    text NOT NULL CHECK (length(purpose) BETWEEN 1 AND 500),
    person     text CHECK (length(person) BETWEEN 1 AND 200),           -- who came, if it was not the client
    cash_in    numeric NOT NULL,
    cash_out   numeric NOT NULL,
    sealed     bytea NOT NULL, -- the file for the authority
    change_id  uuid NOT NULL REFERENCES platform.change,
    sent_on    date,
    receipt    text CHECK (length(receipt) BETWEEN 1 AND 60),
    sent_by    uuid REFERENCES platform.change,
    PRIMARY KEY (large_id, number),
    CHECK (num_nonnulls(sent_on, receipt, sent_by) IN (0, 3))
);
GRANT SELECT, INSERT, UPDATE (sent_on, receipt, sent_by) ON monitoring.large_file TO binas_app;
CREATE TRIGGER sent_stays BEFORE UPDATE ON monitoring.large_file FOR EACH ROW WHEN (OLD.sent_on IS NOT NULL) EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON monitoring.large_file FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- A payment that a rule stopped before it was booked. about_id is the account,
-- or the money sent by name.
CREATE TABLE monitoring.held (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    rule        text NOT NULL CHECK (rule IN ('hold_new', 'hold_fast', 'hold_slept', 'hold_sent')),
    kind        text NOT NULL CHECK (kind IN ('withdrawal', 'transfer', 'remittance')),
    about_id    uuid NOT NULL,
    client_id   uuid NOT NULL,
    to_id       uuid,          -- the client who gets a transfer
    office_id   uuid NOT NULL, -- where the client stands
    currency    text NOT NULL,
    amount      platform.amount NOT NULL CHECK (amount > 0),
    standing    boolean NOT NULL,
    user_id     uuid,          -- who asked, nobody at night
    held_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    told        boolean NOT NULL DEFAULT false,
    state       text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'let_go', 'used', 'refused', 'over')),
    reason      text CHECK (length(reason) BETWEEN 1 AND 500),
    good_until  date,          -- a payment that was let go can be booked until then
    refused_on  date,
    entry_id    uuid,
    version     integer NOT NULL DEFAULT 1,
    change_id   uuid REFERENCES platform.change,
    CHECK ((state IN ('let_go', 'used')) = (good_until IS NOT NULL)),
    CHECK ((state = 'refused') = (refused_on IS NOT NULL)),
    CHECK ((state = 'used') = (entry_id IS NOT NULL)),
    CHECK ((state IN ('waiting', 'over')) = (change_id IS NULL))
);
CREATE UNIQUE INDEX held_once ON monitoring.held (about_id, kind, amount) WHERE state = 'waiting';
CREATE INDEX held_about ON monitoring.held (about_id, id);
GRANT SELECT, INSERT, UPDATE (client_id, told, state, reason, good_until, refused_on, entry_id, version, change_id) ON monitoring.held TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON monitoring.held FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
