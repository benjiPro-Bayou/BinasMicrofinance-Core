-- The compliance office confirmed that this client is on a list that keeps
-- people out. Who was active already stays it, with a high risk.
ALTER TABLE clients.client ADD COLUMN listed boolean NOT NULL DEFAULT false;
GRANT UPDATE (listed) ON clients.client TO binas_app;
