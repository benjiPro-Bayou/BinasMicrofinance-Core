-- Piece 1H: color and logo of the institution, for the portals.

CREATE TABLE organisation.theme (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    color     text NOT NULL CHECK (color ~ '^#[0-9a-f]{6}$'),
    logo      text CHECK (length(logo) <= 280000), -- a small picture as a data address
    version   integer NOT NULL CHECK (version > 0),
    change_id uuid NOT NULL REFERENCES platform.change
);
GRANT SELECT, INSERT, UPDATE ON organisation.theme TO binas_app;
