-- Piece 3B: menus of every portal and channel.

CREATE SCHEMA menus;
GRANT USAGE ON SCHEMA menus TO binas_app;

-- Versions of each menu. The newest one whose time has come counts. Without
-- one, the menu of the program itself does.
CREATE TABLE menus.version (
    menu      text NOT NULL CHECK (menu ~ '^[a-z][a-z-]{1,39}$'),
    number    integer NOT NULL CHECK (number > 0),
    starts_at timestamptz NOT NULL,
    made_at   timestamptz NOT NULL DEFAULT now(),
    note      text NOT NULL CHECK (length(note) BETWEEN 1 AND 300),
    content   jsonb NOT NULL,
    change_id uuid NOT NULL REFERENCES platform.change,
    PRIMARY KEY (menu, number)
);
GRANT SELECT, INSERT ON menus.version TO binas_app;
CREATE TRIGGER refuse_rewrite BEFORE UPDATE OR DELETE ON menus.version FOR EACH ROW EXECUTE FUNCTION platform.refuse_rewrite();
