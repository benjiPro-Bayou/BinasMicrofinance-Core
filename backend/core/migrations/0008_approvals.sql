-- Piece 1H: maker and checker.

CREATE SCHEMA approvals;
GRANT USAGE ON SCHEMA approvals TO binas_app;

-- Who checks an action, at which office, from which amount. Without a rule,
-- one person with the right to check does it. No rule can say "nobody".
CREATE TABLE approvals.rule (
    id          uuid PRIMARY KEY,
    action      text NOT NULL CHECK (action ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    office_id   uuid, -- with the offices below it; nothing: everywhere
    starts_at   timestamptz NOT NULL,
    -- [{"from_amount": "0", "who": [{"kind": "right"}]}], one checker for each "who".
    steps       jsonb NOT NULL CHECK (jsonb_typeof(steps) = 'array' AND jsonb_array_length(steps) BETWEEN 1 AND 5
                    AND NOT jsonb_path_exists(steps, '$[*] ? (!(@.who.size() >= 1 && @.who.size() <= 3))')),
    -- When nobody answers, somebody at a higher office may.
    then_higher boolean NOT NULL,
    reason      text NOT NULL CHECK (reason <> ''),
    status      text NOT NULL CHECK (status IN ('active', 'disabled')),
    version     integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX rule_action ON approvals.rule (action);
GRANT SELECT, INSERT, UPDATE ON approvals.rule TO binas_app;

CREATE TABLE approvals.setting (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    times     jsonb NOT NULL,
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE ON approvals.setting TO binas_app;

-- Somebody checks for somebody else who is away. It never lasts longer than
-- three months.
CREATE TABLE approvals.stand_in (
    id        uuid PRIMARY KEY,
    away_id   uuid NOT NULL,
    user_id   uuid NOT NULL,
    starts_on date NOT NULL,
    ends_on   date NOT NULL,
    reason    text NOT NULL CHECK (reason <> ''),
    status    text NOT NULL CHECK (status IN ('active', 'disabled')),
    version   integer NOT NULL DEFAULT 1 CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change,
    CHECK (away_id <> user_id),
    CHECK (ends_on BETWEEN starts_on AND starts_on + 92)
);
CREATE INDEX stand_in_user ON approvals.stand_in (user_id);
GRANT SELECT, INSERT, UPDATE ON approvals.stand_in TO binas_app;

-- What waits for a second person, and what became of it.
CREATE TABLE approvals.request (
    id          uuid PRIMARY KEY,
    number      bigint GENERATED ALWAYS AS IDENTITY UNIQUE, -- for people
    action      text NOT NULL,
    maker_id    uuid NOT NULL,
    maker_name  text NOT NULL,    -- as it was, to search
    origin      text NOT NULL,
    asked_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    office_id   uuid,             -- where the rule was looked up; nothing: the whole institution
    offices     uuid[] NOT NULL,  -- everything it touches
    whole       boolean NOT NULL, -- it touches more than offices
    record_type text NOT NULL,
    record_id   uuid,
    name        text,
    amount      platform.amount,
    note        text NOT NULL,    -- of the maker
    -- The request exactly as it came, sealed. Nothing for what is done already.
    content     bytea,
    lines       jsonb NOT NULL CHECK (jsonb_typeof(lines) = 'array'), -- values before and after
    who         jsonb NOT NULL CHECK (jsonb_typeof(who) = 'array' AND jsonb_array_length(who) BETWEEN 1 AND 3),
    then_higher boolean NOT NULL,
    afterwards  boolean NOT NULL, -- stopped first, checked now
    corrects_id uuid REFERENCES approvals.request,
    state       text NOT NULL DEFAULT 'waiting'
                CHECK (state IN ('waiting', 'approved', 'rejected', 'sent_back', 'corrected', 'taken_back', 'ended')),
    closed_at   timestamptz,
    change_id   uuid,             -- what was done
    remind_at   timestamptz,
    raise_at    timestamptz,
    raised_at   timestamptz,
    ends_at     timestamptz,
    CHECK ((state = 'waiting') = (closed_at IS NULL)),
    CHECK (afterwards = (content IS NULL)),
    CHECK (state <> 'approved' OR change_id IS NOT NULL)
);
CREATE INDEX request_waiting ON approvals.request (id) WHERE state = 'waiting';
CREATE INDEX request_maker ON approvals.request (maker_id, id);
CREATE INDEX request_record ON approvals.request (record_type, record_id);
GRANT SELECT, INSERT (id, action, maker_id, maker_name, origin, office_id, offices, whole, record_type, record_id, name, amount, note, content, lines, who,
    then_higher, afterwards, corrects_id, change_id, remind_at, raise_at, ends_at) ON approvals.request TO binas_app;
GRANT UPDATE (state, closed_at, change_id, remind_at, raise_at, raised_at) ON approvals.request TO binas_app;

-- An answer stays as it is. Only what was sent back can still be corrected or
-- taken back.
CREATE FUNCTION approvals.answer_stays() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.state <> 'waiting' AND NOT (OLD.state = 'sent_back' AND NEW.state IN ('corrected', 'taken_back')) THEN
        RAISE EXCEPTION 'request % already has its answer', OLD.number USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER answer_stays BEFORE UPDATE ON approvals.request
    FOR EACH ROW EXECUTE FUNCTION approvals.answer_stays();
CREATE TRIGGER refuse_delete BEFORE DELETE ON approvals.request
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Everything that happened to a request.
CREATE TABLE approvals.step (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    request_id uuid NOT NULL REFERENCES approvals.request,
    what       text NOT NULL CHECK (what IN ('sent', 'approved', 'rejected', 'sent_back', 'corrected', 'taken_back', 'reminded', 'raised', 'ended')),
    user_id    uuid,             -- nothing: the system
    for_id     uuid,             -- the person who is away
    reason     text NOT NULL,
    at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (what NOT IN ('rejected', 'sent_back') OR reason <> ''),
    CHECK (what NOT IN ('sent', 'approved', 'rejected', 'sent_back', 'corrected', 'taken_back') OR user_id IS NOT NULL)
);
CREATE UNIQUE INDEX step_one_yes ON approvals.step (request_id, user_id) WHERE what = 'approved';
CREATE INDEX step_request ON approvals.step (request_id, id);
CREATE INDEX step_user ON approvals.step (user_id, id);
GRANT SELECT, INSERT (request_id, what, user_id, for_id, reason) ON approvals.step TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON approvals.step
    FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();

-- Nobody answers the own request, whatever the program thinks.
CREATE FUNCTION approvals.not_the_maker() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT FROM approvals.request r WHERE r.id = NEW.request_id AND r.maker_id IN (NEW.user_id, NEW.for_id)) THEN
        RAISE EXCEPTION 'nobody answers the own request' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER not_the_maker BEFORE INSERT ON approvals.step
    FOR EACH ROW WHEN (NEW.what IN ('approved', 'rejected', 'sent_back')) EXECUTE FUNCTION approvals.not_the_maker();

-- A change that names an approval has one: for this action, of this maker, and
-- with enough other people behind it. What was stopped first waits for its check.
CREATE FUNCTION approvals.change_is_approved() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.approval_id IS NOT NULL AND NOT EXISTS (
        SELECT FROM approvals.request r
        WHERE r.id = NEW.approval_id AND r.state = 'approved' AND r.change_id = NEW.id AND r.action = NEW.action AND r.maker_id = NEW.actor_id
          AND (SELECT count(DISTINCT s.user_id) FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'approved') >= jsonb_array_length(r.who)
    ) THEN
        RAISE EXCEPTION 'change % (%) has no approval', NEW.id, NEW.action USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    IF NEW.no_approval_reason = 'stop_first' AND NOT EXISTS (SELECT FROM approvals.request r WHERE r.change_id = NEW.id AND r.afterwards) THEN
        RAISE EXCEPTION 'change % (%) is not on the list of a checker', NEW.id, NEW.action USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NULL;
END $$;
CREATE INDEX request_change ON approvals.request (change_id);
CREATE CONSTRAINT TRIGGER needs_approval AFTER INSERT ON platform.change
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION approvals.change_is_approved();
