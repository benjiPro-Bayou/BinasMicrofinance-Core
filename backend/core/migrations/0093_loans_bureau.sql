-- A credit bureau is asked only when the client agreed. The yes, with its day,
-- and the answer of the bureau stay with the application.
ALTER TABLE loans.part
    ADD COLUMN bureau_agreed_on date,
    ADD COLUMN bureau_asked_on  date,
    ADD COLUMN bureau_says      text CHECK (length(bureau_says) BETWEEN 1 AND 500),
    ADD CONSTRAINT part_bureau_asked CHECK ((bureau_asked_on IS NULL) = (bureau_says IS NULL)),
    ADD CONSTRAINT part_bureau_agreed CHECK (bureau_asked_on IS NULL OR bureau_agreed_on IS NOT NULL AND bureau_agreed_on <= bureau_asked_on);
