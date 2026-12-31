-- Vorbereitete Anordnung des globalen Netzes. Sie ist abgeleitet und entsteht
-- bei Bedarf neu.
CREATE TABLE net_layout (
    model  text   PRIMARY KEY,
    print  bigint NOT NULL,              -- Prüfsumme über Seiten und Verbindungen
    size   int    NOT NULL,              -- Punkte bei der letzten vollständigen Rechnung
    points jsonb  NOT NULL               -- Seite -> [x, y]
);
