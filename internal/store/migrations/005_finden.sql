-- Zu jedem Link gehören jetzt die Stellen, an denen er steht. Die Tabelle
-- ist abgeleitet und wird beim nächsten Start neu gefüllt.
DROP TABLE links;

CREATE TABLE links (
    from_page   bigint NOT NULL REFERENCES pages ON DELETE CASCADE,
    target_key  text   NOT NULL,         -- wie geschrieben, in Vergleichsform
    target_base text   NOT NULL,         -- davon nur der Name ohne Ordner
    resolved    text   NOT NULL,         -- die gemeinte Seite
    places      int[]  NOT NULL,         -- Nummern der Links im Text, leer bei bloßen Anhängen
    lines       int[]  NOT NULL,         -- ihre Zeilen
    PRIMARY KEY (from_page, target_key)
);
CREATE INDEX links_base ON links (target_base);

-- Persönliche Anzeigeoptionen eines Kontos.
ALTER TABLE users ADD COLUMN display jsonb NOT NULL DEFAULT '{}';
