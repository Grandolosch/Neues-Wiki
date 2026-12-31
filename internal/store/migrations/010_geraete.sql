-- Schlüssel für Programme wie Obsidian, die im Namen eines Kontos auf das
-- Wiki zugreifen. Wie bei Anmeldungen liegt hier nur die Prüfsumme.
CREATE TABLE devices (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    name    text        NOT NULL,
    hash    bytea       NOT NULL UNIQUE,
    created timestamptz NOT NULL DEFAULT now(),
    used    timestamptz                       -- auf eine Stunde genau
);
CREATE INDEX devices_user ON devices (user_id);
