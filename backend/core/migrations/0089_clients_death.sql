-- A client who died and for whom something is still to be done.
ALTER TABLE clients.client DROP CONSTRAINT client_status_check;
ALTER TABLE clients.client ADD CONSTRAINT client_status_check CHECK (status IN ('pending', 'active', 'closed', 'rejected', 'withdrawn', 'merged', 'deceased'));
