-- Piece 2C, second part: deposits with a term, notices, payments that wait for
-- signatures, and standing instructions.

-- A deposit keeps the version of its product that was agreed.
ALTER TABLE accounts.account ADD terms_version integer;
GRANT UPDATE (terms_version) ON accounts.account TO binas_app;

-- What was agreed for a deposit with a term. A renewal is a new round.
CREATE TABLE accounts.term (
    account_id  uuid NOT NULL REFERENCES accounts.account,
    round       integer NOT NULL CHECK (round > 0),
    amount      platform.amount NOT NULL CHECK (amount > 0), -- or each part of a recurring one
    every       integer NOT NULL CHECK (every >= 0),         -- zero: paid once
    every_unit  text NOT NULL CHECK (every_unit IN ('days', 'weeks', 'months')),
    length      integer NOT NULL CHECK (length > 0),
    unit        text NOT NULL CHECK (unit IN ('days', 'weeks', 'months')),
    rate        numeric NOT NULL CHECK (rate >= 0),
    less        numeric NOT NULL DEFAULT 0 CHECK (less >= 0), -- taken off the rate, because deposits were missed
    on_end      text NOT NULL CHECK (on_end IN ('pay_out', 'renew_amount', 'renew_all')),
    to_id       uuid REFERENCES accounts.account,             -- gets the money at the end
    interest_to uuid REFERENCES accounts.account,             -- gets the interest each time
    status      text NOT NULL CHECK (status IN ('pending', 'open', 'waits', 'ended', 'renewed', 'early', 'withdrawn')),
    from_on     date,
    until_on    date CHECK (until_on > from_on),
    pay_on      date,                                         -- after a day off
    look_on     date,                                         -- the next day on which a part can be late
    late_parts  integer[] NOT NULL DEFAULT '{}',
    ended_on    date,
    note        text,
    PRIMARY KEY (account_id, round),
    CHECK (status IN ('pending', 'withdrawn') OR until_on IS NOT NULL)
);
CREATE UNIQUE INDEX term_now ON accounts.term (account_id) WHERE status IN ('pending', 'open', 'waits');
CREATE INDEX term_ends ON accounts.term (until_on, account_id) WHERE status = 'open';
CREATE INDEX term_waits ON accounts.term (pay_on, account_id) WHERE status = 'waits';
CREATE INDEX term_look ON accounts.term (look_on, account_id) WHERE status = 'open' AND look_on IS NOT NULL;
CREATE INDEX term_interest ON accounts.term (account_id) WHERE status = 'open' AND interest_to IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (less, on_end, to_id, interest_to, status, from_on, until_on, pay_on, look_on, late_parts, ended_on, note) ON accounts.term TO binas_app;

-- Money that the client wants after the days of notice.
CREATE TABLE accounts.notice (
    id         uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts.account,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    given_on   date NOT NULL,
    free_on    date NOT NULL,
    ended_on   date,
    reason     text,
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX notice_of ON accounts.notice (account_id, id);
GRANT SELECT, INSERT, UPDATE (ended_on, reason) ON accounts.notice TO binas_app;

-- Which payment used which notice. A payment that is taken back uses nothing.
CREATE TABLE accounts.notice_use (
    notice_id uuid NOT NULL REFERENCES accounts.notice,
    entry_id  uuid NOT NULL,
    amount    platform.amount NOT NULL CHECK (amount > 0),
    PRIMARY KEY (notice_id, entry_id)
);
GRANT SELECT, INSERT ON accounts.notice_use TO binas_app;

-- A payment that waits until everybody signed who must.
CREATE TABLE accounts.payment_order (
    id         uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts.account,
    kind       text NOT NULL CHECK (kind IN ('withdrawal', 'transfer')),
    amount     platform.amount NOT NULL CHECK (amount > 0),
    to_id      uuid REFERENCES accounts.account,
    note       text,
    written_on date NOT NULL,
    until_on   date,
    entry_id   uuid,
    ended_on   date,
    reason     text,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((kind = 'transfer') = (to_id IS NOT NULL)),
    CHECK (entry_id IS NULL OR ended_on IS NOT NULL)
);
CREATE INDEX payment_order_of ON accounts.payment_order (account_id, id);
GRANT SELECT, INSERT, UPDATE (entry_id, ended_on, reason) ON accounts.payment_order TO binas_app;

CREATE TABLE accounts.signature (
    order_id  uuid NOT NULL REFERENCES accounts.payment_order,
    client_id uuid NOT NULL,
    signed_on date NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (order_id, client_id)
);
CREATE INDEX signature_client ON accounts.signature (client_id);
GRANT SELECT, INSERT, UPDATE (client_id), DELETE ON accounts.signature TO binas_app;

-- Money that goes from one account to another again and again.
CREATE TABLE accounts.standing (
    id         uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts.account,
    to_id      uuid NOT NULL REFERENCES accounts.account,
    name       text NOT NULL,
    amount     platform.amount NOT NULL CHECK (amount > 0),
    every      integer NOT NULL CHECK (every >= 0), -- zero: once
    unit       text NOT NULL CHECK (unit IN ('days', 'weeks', 'months')),
    first_on   date NOT NULL,
    until_on   date,
    tries      integer NOT NULL CHECK (tries BETWEEN 0 AND 30),
    signed_by  uuid[] NOT NULL,
    status     text NOT NULL CHECK (status IN ('active', 'done', 'ended')),
    turn       integer NOT NULL DEFAULT 0, -- how often it was due before
    due_on     date NOT NULL,              -- the next time
    try_on     date NOT NULL,              -- the same day, or later when there was too little money
    reason     text,
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK (account_id <> to_id)
);
CREATE INDEX standing_of ON accounts.standing (account_id, id);
CREATE INDEX standing_to ON accounts.standing (to_id) WHERE status = 'active';
CREATE INDEX standing_newest ON accounts.standing (status, id);
CREATE INDEX standing_due ON accounts.standing (try_on, id) WHERE status = 'active';
GRANT SELECT, INSERT, UPDATE (status, turn, due_on, try_on, reason, signed_by) ON accounts.standing TO binas_app;

-- Each time it was due. The key makes sure that it is paid once.
CREATE TABLE accounts.standing_run (
    standing_id uuid NOT NULL REFERENCES accounts.standing,
    due_on      date NOT NULL,
    status      text NOT NULL CHECK (status IN ('again', 'paid', 'failed')),
    tries       integer NOT NULL,
    last_on     date NOT NULL,
    why         text,
    entry_id    uuid,
    PRIMARY KEY (standing_id, due_on),
    CHECK ((status = 'paid') = (entry_id IS NOT NULL))
);
GRANT SELECT, INSERT, UPDATE (status, tries, last_on, why, entry_id) ON accounts.standing_run TO binas_app;

-- What clients must hear about their accounts. The night writes it down, and
-- it is sent as soon as the night is over.
CREATE TABLE accounts.tell (
    id        uuid PRIMARY KEY DEFAULT uuidv7(),
    client_id uuid NOT NULL,
    kind      text NOT NULL,
    fields    jsonb NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON accounts.tell TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['term', 'notice', 'notice_use', 'payment_order', 'standing', 'standing_run'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_delete BEFORE DELETE ON accounts.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;
