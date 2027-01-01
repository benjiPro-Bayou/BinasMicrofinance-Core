-- Piece 3J: a statement of each month that comes by itself. The night after the
-- first day of a month makes the one of the month before ready and tells the
-- client. The lines are read when the client opens it.

CREATE TABLE accounts.statement_rule (
    account_id  uuid PRIMARY KEY REFERENCES accounts.account,
    ready_until date NOT NULL, -- everything until this day was made ready
    change_id   uuid NOT NULL REFERENCES platform.change
);
CREATE INDEX statement_rule_ready ON accounts.statement_rule (ready_until, account_id);
GRANT SELECT, INSERT, DELETE, UPDATE (ready_until, change_id) ON accounts.statement_rule TO binas_app;

CREATE TABLE accounts.statement_ready (
    account_id uuid NOT NULL REFERENCES accounts.account,
    from_on    date NOT NULL,
    until_on   date NOT NULL CHECK (until_on >= from_on),
    made_on    date NOT NULL,
    PRIMARY KEY (account_id, from_on)
);
GRANT SELECT, INSERT ON accounts.statement_ready TO binas_app;
