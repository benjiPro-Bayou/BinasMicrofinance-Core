-- A job without a time of its own: it runs when somebody asks for it.
INSERT INTO jobs.job (name, runs_at, active) VALUES ('provisions', '05:00', false);
