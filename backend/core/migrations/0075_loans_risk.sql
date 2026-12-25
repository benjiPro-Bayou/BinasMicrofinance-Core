-- Piece 2G: how the running loans stand at the end of each month, for each
-- office and loan officer. The night writes the row of the month again until
-- the month is over.
CREATE TABLE loans.month (
    month        date NOT NULL CHECK (extract(day FROM month) = 1),
    office_id    uuid NOT NULL REFERENCES organisation.office,
    officer_id   uuid NOT NULL,
    currency     text NOT NULL,
    until_on     date NOT NULL,          -- the last day that counts in it
    loans        integer NOT NULL,
    late_loans   integer NOT NULL,
    balance      numeric(24, 6) NOT NULL,
    late_balance numeric(24, 6) NOT NULL, -- the whole balance of the loans that are late
    past         numeric(24, 6) NOT NULL, -- what is past its day
    PRIMARY KEY (office_id, currency, month, officer_id)
);
CREATE INDEX month_month ON loans.month (month);
GRANT SELECT, INSERT, DELETE ON loans.month TO binas_app;
