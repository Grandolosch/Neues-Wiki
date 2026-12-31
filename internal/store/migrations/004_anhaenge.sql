-- Wovon das HTML einer Seite außer ihrem Text noch abhängt: Anhänge und
-- Verzeichnisse der Unterseiten. Beides ist abgeleitet wie die Seiten selbst.
CREATE TABLE page_uses (
    from_page bigint NOT NULL REFERENCES pages ON DELETE CASCADE,
    what      text   NOT NULL,
    PRIMARY KEY (from_page, what)
);
CREATE INDEX page_uses_what ON page_uses (what);

-- Die letzte Änderung, die in diesen Tabellen angekommen ist.
CREATE TABLE index_state (
    one    boolean PRIMARY KEY CHECK (one),
    change integer NOT NULL
);
