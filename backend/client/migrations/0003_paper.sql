-- Piece 3F: the statements that were made as a file. Only the number and the
-- fingerprint stay, never the file and never whose it is, so that anybody who
-- is shown a statement can find out whether it is ours and unchanged.

CREATE SCHEMA paper;
GRANT USAGE ON SCHEMA paper TO binas_app;

CREATE TABLE paper.file (
    number   text PRIMARY KEY CHECK (length(number) = 16),
    print    bytea NOT NULL UNIQUE CHECK (length(print) = 32), -- SHA-256 of the file
    from_on  date NOT NULL,
    until_on date NOT NULL,
    made_at  timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT ON paper.file TO binas_app;
