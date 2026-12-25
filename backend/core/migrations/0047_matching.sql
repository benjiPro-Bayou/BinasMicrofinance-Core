-- Piece 2I, second part: what a bank, a mobile money company or a payment
-- switch says about an account is laid beside what the books say. Lines that
-- fit are tied together. Every other line has an owner and a last day.

CREATE SCHEMA matching;
GRANT USAGE ON SCHEMA matching TO binas_app;

-- An account at a bank or a company, with its account in the ledger.
CREATE TABLE matching.source (
    id           uuid PRIMARY KEY,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind         text NOT NULL CHECK (kind IN ('bank', 'mobile_money', 'switch')),
    account_id   uuid NOT NULL REFERENCES ledger.account,
    office_id    uuid NOT NULL REFERENCES organisation.office,
    below        boolean NOT NULL, -- also what the offices below book on the account
    currency     text NOT NULL REFERENCES organisation.currency,
    starts_on    date NOT NULL,
    owner_id     uuid NOT NULL REFERENCES organisation.employee,
    days         integer NOT NULL CHECK (days BETWEEN 1 AND 365), -- to find out what a line is
    status       text NOT NULL CHECK (status IN ('active', 'closed')),
    collected_at timestamptz,
    version      integer NOT NULL CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX source_name ON matching.source (lower(name));
CREATE INDEX source_office ON matching.source (office_id);
GRANT SELECT, INSERT, UPDATE (name, kind, owner_id, days, status, collected_at, version, change_id) ON matching.source TO binas_app;

CREATE TABLE matching.match (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    source_id   uuid NOT NULL REFERENCES matching.source,
    automatic   boolean NOT NULL,
    comment     text CHECK (length(comment) BETWEEN 1 AND 300),
    change_id   uuid NOT NULL REFERENCES platform.change,
    undone_by   uuid REFERENCES platform.change
);
CREATE INDEX match_source ON matching.match (source_id, id);
GRANT SELECT, INSERT, UPDATE (undone_by) ON matching.match TO binas_app;

-- Lines of both sides. The amount is above zero when money came in.
CREATE TABLE matching.line (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    source_id    uuid NOT NULL REFERENCES matching.source,
    side         text NOT NULL CHECK (side IN ('statement', 'books')),
    date         date NOT NULL,
    amount       numeric NOT NULL CHECK (amount <> 0),
    reference    text CHECK (length(reference) <= 100),
    -- Banks write the same number with spaces, dashes and small letters.
    reference_key text NOT NULL GENERATED ALWAYS AS (upper(regexp_replace(coalesce(reference, ''), '[^A-Za-z0-9]', '', 'g'))) STORED,
    description  text NOT NULL CHECK (length(description) <= 300),
    number       text CHECK (length(number) BETWEEN 1 AND 60), -- of the line, as the bank gives it
    balance      numeric, -- after this line, as the bank says
    office_id    uuid NOT NULL,
    entry_id     uuid,
    entry_line   smallint,
    entry_number bigint,
    owner_id     uuid NOT NULL REFERENCES organisation.employee,
    due_on       date NOT NULL,
    match_id     uuid REFERENCES matching.match,
    by_hand      boolean NOT NULL DEFAULT false, -- somebody undid a match, so the system leaves it alone
    version      integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id    uuid NOT NULL REFERENCES platform.change,
    CONSTRAINT line_side CHECK (CASE side WHEN 'statement' THEN number IS NOT NULL AND num_nonnulls(entry_id, entry_line, entry_number) = 0
        ELSE number IS NULL AND balance IS NULL AND num_nonnulls(entry_id, entry_line, entry_number) = 3 END)
);
CREATE UNIQUE INDEX line_twice ON matching.line (source_id, number) WHERE side = 'statement';
-- One line of the ledger lies beside one statement only.
CREATE UNIQUE INDEX line_entry ON matching.line (entry_id, entry_line) WHERE side = 'books';
CREATE INDEX line_open ON matching.line (source_id, side, due_on, id) WHERE match_id IS NULL;
CREATE INDEX line_reference ON matching.line (source_id, side, amount, reference_key, date) WHERE match_id IS NULL;
CREATE INDEX line_match ON matching.line (match_id) WHERE match_id IS NOT NULL;
CREATE INDEX line_done ON matching.line (source_id, side, date DESC, id DESC) WHERE match_id IS NOT NULL;
CREATE INDEX line_last ON matching.line (source_id, date DESC, id DESC) WHERE balance IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (owner_id, due_on, match_id, by_hand, version, change_id) ON matching.line TO binas_app;

CREATE TRIGGER refuse_delete BEFORE DELETE ON matching.source FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON matching.match FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
CREATE TRIGGER refuse_delete BEFORE DELETE ON matching.line FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
