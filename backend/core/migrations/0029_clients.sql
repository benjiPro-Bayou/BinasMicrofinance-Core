-- Piece 2B: groups and centers, and clients from an old system.

-- Groups and centers are clients too. Two open ones of an office never have
-- the same name, and a list of them does not go through millions of persons.

CREATE UNIQUE INDEX client_group_name ON clients.client (office_id, kind, normal) WHERE kind IN ('group', 'center') AND status = 'active';
CREATE INDEX client_group ON clients.client (kind, normal, id) WHERE kind IN ('group', 'center');

-- Clients from an old system come as they are. What is missing is shown until
-- somebody adds it, and so long the level of the old system counts, but not
-- for ever.
ALTER TABLE clients.client ADD COLUMN level_until date, ADD COLUMN incomplete boolean NOT NULL DEFAULT false;
GRANT UPDATE (level_until, incomplete) ON clients.client TO binas_app;
CREATE INDEX client_old_level ON clients.client (level_until) WHERE level_until IS NOT NULL;
CREATE INDEX client_incomplete ON clients.client (normal, id) WHERE incomplete AND status = 'active';
