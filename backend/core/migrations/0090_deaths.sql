-- Piece 2H: what is still to do after the death of a client.

CREATE SCHEMA deaths;
GRANT USAGE ON SCHEMA deaths TO binas_app;

CREATE TABLE deaths.death (
    id         uuid PRIMARY KEY,
    client_id  uuid NOT NULL,
    office_id  uuid NOT NULL,
    died_on    date NOT NULL,
    told_by    text NOT NULL CHECK (length(told_by) BETWEEN 1 AND 120),
    family     text NOT NULL CHECK (length(family) BETWEEN 1 AND 120),
    relation   text CHECK (length(relation) BETWEEN 1 AND 60),
    note       text CHECK (length(note) BETWEEN 1 AND 300),
    files      uuid[] NOT NULL,
    state      text NOT NULL CHECK (state IN ('open', 'finished', 'withdrawn')),
    reason     text CHECK (length(reason) BETWEEN 1 AND 300),
    written_on date NOT NULL,
    written_at timestamptz NOT NULL DEFAULT now(),
    went       boolean NOT NULL DEFAULT false,  -- something on an account of the client went to somebody else
    version    integer NOT NULL CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((state = 'withdrawn') = (reason IS NOT NULL))
);
CREATE INDEX death_office ON deaths.death (office_id, id DESC);
CREATE UNIQUE INDEX death_client ON deaths.death (client_id) WHERE state <> 'withdrawn';
GRANT SELECT, INSERT, UPDATE (client_id, office_id, files, state, reason, went, version, change_id) ON deaths.death TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON deaths.death FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Who pays each loan, and what the insurer said.
CREATE TABLE deaths.loan (
    death_id    uuid NOT NULL REFERENCES deaths.death,
    loan_id     uuid NOT NULL,
    payer       text CHECK (payer IN ('insurer', 'guarantor', 'family', 'savings')),
    claim       text CHECK (claim IN ('asked', 'paid', 'refused')),
    asked_on    date,
    answered_on date,
    paid        platform.amount CHECK (paid > 0),
    movement_id uuid,          -- of the loan, for what the insurer paid
    note        text CHECK (length(note) BETWEEN 1 AND 300),
    PRIMARY KEY (death_id, loan_id),
    CHECK ((claim IS NULL) = (asked_on IS NULL)),
    CHECK ((coalesce(claim, 'asked') = 'asked') = (answered_on IS NULL)),
    CHECK ((claim IS NOT DISTINCT FROM 'paid') = (paid IS NOT NULL) AND (paid IS NULL) = (movement_id IS NULL)),
    CHECK (payer IS DISTINCT FROM 'insurer' OR claim IS NOT NULL)
);
GRANT SELECT, INSERT, UPDATE (payer, claim, asked_on, answered_on, paid, movement_id, note) ON deaths.loan TO binas_app;

-- For reports. Only the offices of the reader, see 0022.
CREATE VIEW deaths.reported AS
SELECT d.id AS death_id, d.client_id, d.office_id, d.died_on, d.state, d.written_at,
    (SELECT count(*) FROM deaths.loan l WHERE l.death_id = d.id)::integer AS loans, (SELECT count(*) FROM deaths.loan l WHERE l.death_id = d.id AND l.claim = 'asked')::integer AS claims_open,
    (SELECT coalesce(sum(l.paid), 0)::numeric FROM deaths.loan l WHERE l.death_id = d.id) AS insurer_paid
FROM deaths.death d;
CREATE VIEW report.deaths_deaths WITH (security_barrier) AS
SELECT * FROM deaths.reported WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM deaths.reported WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));
GRANT SELECT ON report.deaths_deaths TO binas_report;
