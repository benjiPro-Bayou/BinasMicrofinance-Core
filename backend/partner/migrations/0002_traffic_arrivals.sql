-- Messages that partners send to us stand in the same record.
ALTER TABLE traffic.message ADD COLUMN came boolean NOT NULL DEFAULT false;
