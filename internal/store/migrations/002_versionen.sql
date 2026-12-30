-- Seiten kommen jetzt aus dem Versionsspeicher und tragen dessen Nummern.
-- Der Inhalt ist abgeleitet und wird beim nächsten Start neu aufgebaut.
DROP TABLE links, pages;

CREATE TABLE pages (
    id          bigint PRIMARY KEY,
    key         text   NOT NULL UNIQUE,  -- Vergleichsform des Pfads
    path        text   NOT NULL,         -- Pfad in der angezeigten Schreibweise
    title       text   NOT NULL,
    hash        text   NOT NULL,         -- Fassung im Versionsspeicher
    source      text   NOT NULL,
    html        text   NOT NULL,
    headings    jsonb  NOT NULL,
    description text   NOT NULL,
    etag        text   NOT NULL,         -- Prüfsumme über alles Sichtbare
    render_id   text   NOT NULL          -- Stand der Umwandlung
);

CREATE INDEX pages_listing ON pages (title COLLATE "de-x-icu", id);
CREATE INDEX pages_key_prefix ON pages (key text_pattern_ops);

CREATE TABLE links (
    from_page   bigint NOT NULL REFERENCES pages ON DELETE CASCADE,
    target_key  text   NOT NULL,         -- wie geschrieben, in Vergleichsform
    target_base text   NOT NULL,         -- davon nur der Name ohne Ordner
    resolved    text   NOT NULL,         -- Vergleichsform der gemeinten Seite
    PRIMARY KEY (from_page, target_key)
);

CREATE INDEX links_base ON links (target_base);
CREATE INDEX links_resolved ON links (resolved);
