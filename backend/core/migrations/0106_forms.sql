-- Piece 3B: what a payer fills in for a service of a partner.

CREATE SCHEMA forms;
GRANT USAGE ON SCHEMA forms TO binas_app;
CREATE TABLE forms.form (
    id         uuid PRIMARY KEY,
    version    integer NOT NULL CHECK (version > 0),
    partner_id uuid NOT NULL REFERENCES partners.partner,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    active     boolean NOT NULL,
    content    jsonb NOT NULL,
    change_id  uuid NOT NULL REFERENCES platform.change
);
CREATE UNIQUE INDEX form_name ON forms.form (lower(name));
CREATE INDEX form_partner ON forms.form (partner_id);
GRANT SELECT, INSERT, UPDATE (version, name, active, content, change_id) ON forms.form TO binas_app;
CREATE TRIGGER refuse_delete BEFORE DELETE ON forms.form FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
