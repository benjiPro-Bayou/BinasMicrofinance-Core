-- Organisation: the currencies and the business date. Offices follow in 1D.

CREATE SCHEMA organisation;
GRANT USAGE ON SCHEMA organisation TO binas_app;

CREATE TABLE organisation.currency (
    code      text PRIMARY KEY CHECK (code ~ '^[A-Z]{3}$'),
    name      text NOT NULL CHECK (name <> ''),
    decimals  smallint NOT NULL CHECK (decimals BETWEEN 0 AND 6),
    rounding  text NOT NULL CHECK (rounding IN ('half_up', 'half_even')),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT ON organisation.currency TO binas_app;

-- The working day of the books, moved only by the day end. The real time of
-- each change is saved apart from it.
CREATE TABLE organisation.business_date (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    date      date NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT ON organisation.business_date TO binas_app;
