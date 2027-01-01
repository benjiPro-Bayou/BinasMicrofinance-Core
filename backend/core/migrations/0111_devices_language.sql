-- The language that stands on the phone, for the code of somebody who has no
-- session yet.
ALTER TABLE devices.attempt ADD COLUMN language text CHECK (length(language) BETWEEN 2 AND 10);
