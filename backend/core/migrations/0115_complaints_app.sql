-- Piece 3F: a client complains in the app.
ALTER TABLE complaints.complaint DROP CONSTRAINT complaint_came_check;
ALTER TABLE complaints.complaint ADD CONSTRAINT complaint_came_check CHECK (came IN ('branch', 'phone', 'letter', 'other_person', 'app'));
