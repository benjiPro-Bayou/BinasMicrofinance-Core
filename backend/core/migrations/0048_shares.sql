-- Piece 2C: member shares. The ledger keeps what was paid for them; here is how
-- many there are, when they were bought, and what they earned.

CREATE SCHEMA shares;
GRANT USAGE ON SCHEMA shares TO binas_app;
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA platform;

CREATE TABLE shares.account (
    id         uuid PRIMARY KEY,
    number     text NOT NULL,
    client_id  uuid NOT NULL,
    office_id  uuid NOT NULL,
    product_id uuid NOT NULL,
    currency   text NOT NULL,
    -- The savings account that pays for shares and gets the dividends.
    money_id   uuid NOT NULL,
    -- The ledger account that keeps what was paid. It stays when the product
    -- takes another one for new accounts.
    control_id uuid NOT NULL,
    status     text NOT NULL CHECK (status IN ('active', 'closed')),
    shares     bigint NOT NULL CHECK (shares >= 0),
    opened_on  date NOT NULL,
    closed_on  date,
    version    integer NOT NULL CHECK (version > 0),
    change_id  uuid NOT NULL REFERENCES platform.change,
    CHECK ((status = 'closed') = (closed_on IS NOT NULL)),
    CHECK ((status = 'closed') = (shares = 0))
);
CREATE INDEX account_client ON shares.account (client_id);
CREATE INDEX account_office ON shares.account (office_id, id);
CREATE INDEX account_product ON shares.account (product_id, id);
CREATE INDEX account_money ON shares.account (money_id);
GRANT SELECT, INSERT ON shares.account TO binas_app;
GRANT UPDATE (client_id, office_id, money_id, status, shares, closed_on, version, change_id) ON shares.account TO binas_app;

-- How many shares of a product are with clients. Never more than are issued.
CREATE TABLE shares.issued (
    product_id uuid PRIMARY KEY,
    shares     bigint NOT NULL CHECK (shares >= 0)
);
GRANT SELECT, INSERT, UPDATE ON shares.issued TO binas_app;

CREATE TABLE shares.movement (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    account_id    uuid NOT NULL REFERENCES shares.account,
    entry_id      uuid NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('purchase', 'return', 'opening')),
    shares        bigint NOT NULL CHECK (shares <> 0),    -- below zero they went back
    price         platform.amount NOT NULL CHECK (price > 0),
    amount        platform.amount NOT NULL CHECK (amount >= 0),
    charges       platform.amount NOT NULL CHECK (charges >= 0),
    business_date date NOT NULL,
    value_on      date NOT NULL,                          -- from here on it counts for dividends
    note          text,
    undoes        uuid UNIQUE REFERENCES shares.movement,
    change_id     uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX movement_account ON shares.movement (account_id, id);
GRANT SELECT, INSERT (id, account_id, entry_id, kind, shares, price, amount, charges, business_date, value_on, note, undoes, change_id) ON shares.movement TO binas_app;

-- Shares that were bought together. The oldest go back first.
CREATE TABLE shares.lot (
    id         uuid PRIMARY KEY REFERENCES shares.movement,
    account_id uuid NOT NULL REFERENCES shares.account,
    bought_on  date NOT NULL,
    price      platform.amount NOT NULL,
    shares     bigint NOT NULL CHECK (shares > 0),
    left_over  bigint NOT NULL CHECK (left_over BETWEEN 0 AND shares),
    paid       platform.amount NOT NULL,                  -- for those that are left
    CHECK ((left_over = 0) = (paid = 0))
);
CREATE INDEX lot_left ON shares.lot (account_id, bought_on, id) WHERE left_over > 0;
GRANT SELECT, INSERT, UPDATE (left_over, paid) ON shares.lot TO binas_app;

CREATE TABLE shares.lot_use (
    movement_id uuid NOT NULL REFERENCES shares.movement,
    lot_id      uuid NOT NULL REFERENCES shares.lot,
    shares      bigint NOT NULL CHECK (shares > 0),
    paid        platform.amount NOT NULL,
    PRIMARY KEY (movement_id, lot_id)
);
GRANT SELECT, INSERT ON shares.lot_use TO binas_app;

CREATE TABLE shares.dividend (
    id          uuid PRIMARY KEY,
    product_id  uuid NOT NULL,
    currency    text NOT NULL,
    from_on     date NOT NULL,
    until_on    date NOT NULL,                            -- the last day that counts
    each        platform.amount CHECK (each > 0),
    pool        platform.amount CHECK (pool > 0),
    paid_from   uuid NOT NULL,
    status      text NOT NULL CHECK (status IN ('declared', 'paying', 'paid', 'ended')),
    declared_on date NOT NULL,
    reason      text,
    holders     integer,
    left_out    integer,
    share_days  bigint,
    gross       platform.amount,
    tax         platform.amount,
    net         platform.amount,
    version     integer NOT NULL CHECK (version > 0),
    change_id   uuid NOT NULL REFERENCES platform.change,
    CHECK (from_on <= until_on),
    CHECK ((each IS NULL) <> (pool IS NULL)),
    CHECK ((status IN ('paying', 'paid')) = (gross IS NOT NULL)),
    -- No day of a product is paid twice.
    EXCLUDE USING gist (product_id WITH =, daterange(from_on, until_on, '[]') WITH &&) WHERE (status <> 'ended')
);
CREATE INDEX dividend_open ON shares.dividend (id) WHERE status IN ('declared', 'paying');
GRANT SELECT, INSERT, UPDATE (status, reason, holders, left_out, share_days, gross, tax, net, version, change_id) ON shares.dividend TO binas_app;

CREATE TABLE shares.payout (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    dividend_id uuid NOT NULL REFERENCES shares.dividend,
    account_id  uuid NOT NULL REFERENCES shares.account,
    office_id   uuid NOT NULL,                            -- where the money waits
    share_days  bigint NOT NULL CHECK (share_days > 0),
    gross       platform.amount NOT NULL CHECK (gross > 0),
    taxes       numeric[] NOT NULL,
    net         platform.amount NOT NULL CHECK (net >= 0),
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'waits', 'paid')),
    note        text,
    paid_on     date,
    entry_id    uuid,
    CHECK ((status = 'paid') = (paid_on IS NOT NULL)),
    UNIQUE (dividend_id, account_id)
);
CREATE INDEX payout_account ON shares.payout (account_id, id);
CREATE INDEX payout_open ON shares.payout (id) WHERE status = 'open';
CREATE INDEX payout_waits ON shares.payout (account_id) WHERE status = 'waits';
GRANT SELECT, INSERT (dividend_id, account_id, office_id, share_days, gross, taxes, net), UPDATE (status, note, paid_on, entry_id) ON shares.payout TO binas_app;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['account', 'issued', 'lot', 'dividend', 'payout'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_delete BEFORE DELETE ON shares.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['movement', 'lot_use'] LOOP
        EXECUTE format('CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON shares.%I FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite()', t);
    END LOOP;
END $$;
