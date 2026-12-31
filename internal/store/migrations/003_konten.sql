-- Anders als Seiten und Links gibt es diese Daten nur hier. Eine neue
-- Tabelle dieser Art gehört auch in die Liste in internal/backup/database.go.
CREATE TABLE settings (
    name  text  PRIMARY KEY,
    value jsonb NOT NULL
);

CREATE TABLE user_groups (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text   NOT NULL,
    key  text   NOT NULL UNIQUE           -- Vergleichsform des Namens
);

CREATE TABLE users (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text        NOT NULL,
    email        text        NOT NULL,
    email_key    text        NOT NULL UNIQUE, -- Vergleichsform der Adresse
    password     text        NOT NULL,        -- Prüfwert, leer ohne Passwort
    confirmed    boolean     NOT NULL,        -- E-Mail-Adresse ist bestätigt
    must_confirm boolean     NOT NULL,        -- vorher keine Anmeldung
    approved     boolean     NOT NULL,
    admin        boolean     NOT NULL,
    group_id     bigint      REFERENCES user_groups ON DELETE SET NULL,
    created      timestamptz NOT NULL DEFAULT now(),
    CHECK (approved OR NOT admin)
);

-- Der Browser kennt den Schlüssel, hier liegt nur seine Prüfsumme.
CREATE TABLE sessions (
    hash        bytea       PRIMARY KEY,
    user_id     bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    stay        boolean     NOT NULL,         -- „Angemeldet bleiben“
    expires     timestamptz NOT NULL,
    reset_until timestamptz                   -- so lange neues Passwort ohne das alte
);
CREATE INDEX sessions_user ON sessions (user_id);

-- Einmal gültige Links aus E-Mails.
CREATE TABLE tokens (
    hash    bytea       PRIMARY KEY,
    user_id bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    purpose text        NOT NULL,
    expires timestamptz NOT NULL
);
CREATE INDEX tokens_user ON tokens (user_id);

CREATE TABLE access_requests (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    state   text        NOT NULL,             -- offen, angenommen oder abgelehnt
    reason  text        NOT NULL DEFAULT '',
    created timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX access_requests_user ON access_requests (user_id, id);
CREATE UNIQUE INDEX access_requests_open ON access_requests (user_id) WHERE state = 'offen';

CREATE TABLE drafts (
    user_id  bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    page_id  bigint      NOT NULL,            -- 0, solange es die Seite nicht gibt
    path_key text        NOT NULL,            -- nur dann ausgefüllt
    path     text        NOT NULL,
    base     integer     NOT NULL,            -- Änderung, auf der er beruht
    text     text        NOT NULL,
    cursor   integer     NOT NULL,
    changed  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, page_id, path_key)
);
