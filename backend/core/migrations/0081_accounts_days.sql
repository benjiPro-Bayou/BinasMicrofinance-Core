-- What came into and went out of the savings and deposits on each day, for each
-- office and product, with what was there at the end of it. A report about a
-- month then reads thirty days and not all movements of ten million clients.
CREATE TABLE accounts.day (
    on_day     date NOT NULL,
    office_id  uuid NOT NULL,
    product_id uuid NOT NULL,
    currency   text NOT NULL,
    accounts   integer NOT NULL,          -- that are not closed
    came       numeric(24, 6) NOT NULL,
    went       numeric(24, 6) NOT NULL,
    balance    numeric(24, 6) NOT NULL,   -- at the end of the day
    PRIMARY KEY (on_day, office_id, product_id, currency)
);
GRANT SELECT, INSERT, DELETE ON accounts.day TO binas_app;
GRANT SELECT ON accounts.reported TO binas_app;

CREATE VIEW report.accounts_days WITH (security_barrier) AS
SELECT * FROM accounts.day WHERE (SELECT report.everywhere())
UNION ALL
SELECT * FROM accounts.day WHERE NOT (SELECT report.everywhere()) AND office_id = ANY (ARRAY(SELECT report.offices()));
GRANT SELECT ON report.accounts_days TO binas_report;
