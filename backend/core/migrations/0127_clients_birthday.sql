-- Piece 3K: who has a birthday, without reading every client.
CREATE INDEX client_birthday ON clients.client ((extract(month FROM born_on) * 100 + extract(day FROM born_on)), id)
    WHERE status = 'active' AND born_on IS NOT NULL;
