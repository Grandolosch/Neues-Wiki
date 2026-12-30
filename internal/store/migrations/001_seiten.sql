-- Alles in diesen Tabellen ist aus den Markdown-Dateien abgeleitet und
-- lässt sich jederzeit neu aufbauen.
CREATE TABLE pages (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key         text        NOT NULL UNIQUE,  -- Vergleichsform des Pfads
    path        text        NOT NULL,         -- Pfad in der Schreibweise der Datei
    title       text        NOT NULL,
    folder      text        NOT NULL,         -- Vergleichsform des Ordners
    file        text        NOT NULL,         -- Datei unterhalb des Seitenordners
    file_size   bigint      NOT NULL,
    file_time   bigint      NOT NULL,         -- Nanosekunden seit 1970
    source      text        NOT NULL,
    html        text        NOT NULL,
    headings    jsonb       NOT NULL,
    description text        NOT NULL,
    etag        text        NOT NULL,         -- Prüfsumme über alles Sichtbare
    render_id   text        NOT NULL          -- Stand der Umwandlung
);

CREATE INDEX pages_listing ON pages (title COLLATE "de-x-icu", id);
CREATE INDEX pages_key_prefix ON pages (key text_pattern_ops);

CREATE TABLE links (
    from_page   bigint NOT NULL REFERENCES pages ON DELETE CASCADE,
    target_key  text   NOT NULL,              -- wie geschrieben, in Vergleichsform
    target_base text   NOT NULL,              -- davon nur der Name ohne Ordner
    resolved    text   NOT NULL,              -- Vergleichsform der gemeinten Seite
    PRIMARY KEY (from_page, target_key)
);

CREATE INDEX links_base ON links (target_base);
CREATE INDEX links_resolved ON links (resolved);
