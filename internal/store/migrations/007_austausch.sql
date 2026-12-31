-- Kommentare hängen an der festen Nummer ihrer Seite und ziehen deshalb beim
-- Umbenennen von selbst mit.
CREATE TABLE comments (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    page_id  bigint      NOT NULL,
    parent   bigint      REFERENCES comments,  -- erster Kommentar der Gruppe, leer bei ihm selbst
    answers  bigint      REFERENCES comments,  -- der Kommentar, auf den geantwortet wurde
    user_id  bigint      REFERENCES users ON DELETE SET NULL,
    author   text        NOT NULL,
    imported boolean     NOT NULL DEFAULT false, -- aus einem anderen Wiki übernommen
    text     text        NOT NULL,             -- leer nach dem Löschen
    created  timestamptz NOT NULL DEFAULT now(),
    edited   timestamptz,
    deleted  timestamptz,
    CHECK ((parent IS NULL) = (answers IS NULL))
);
CREATE INDEX comments_page ON comments (page_id, id);
CREATE INDEX comments_parent ON comments (parent);
CREATE INDEX comments_user ON comments (user_id);

-- Benachrichtigungen über Kommentare anderer.
CREATE TABLE notices (
    user_id    bigint  NOT NULL REFERENCES users ON DELETE CASCADE,
    comment_id bigint  NOT NULL REFERENCES comments ON DELETE CASCADE,
    reply      boolean NOT NULL,               -- Antwort, sonst Kommentar auf einer selbst bearbeiteten Seite
    seen       boolean NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, comment_id)
);
CREATE INDEX notices_new ON notices (user_id) WHERE NOT seen;
CREATE INDEX notices_comment ON notices (comment_id);

CREATE TABLE tickets (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint      NOT NULL REFERENCES users ON DELETE CASCADE, -- wem es gehört
    subject text        NOT NULL,
    state   text        NOT NULL DEFAULT 'offen', -- offen, zurückgezogen, geschlossen oder erledigt
    created timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tickets_user ON tickets (user_id);
CREATE INDEX tickets_open ON tickets (id) WHERE state = 'offen';

CREATE TABLE ticket_messages (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id bigint      NOT NULL REFERENCES tickets ON DELETE CASCADE,
    user_id   bigint      REFERENCES users ON DELETE SET NULL,
    author    text        NOT NULL,
    support   boolean     NOT NULL,            -- von einem Admin, nicht vom Besitzer
    kind      text        NOT NULL,            -- nachricht, notiz (nur für Admins) oder system
    text      text        NOT NULL,
    created   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ticket_messages_ticket ON ticket_messages (ticket_id, id);

-- Bis zu welcher Nachricht jemand ein Ticket gelesen hat.
CREATE TABLE ticket_reads (
    ticket_id bigint NOT NULL REFERENCES tickets ON DELETE CASCADE,
    user_id   bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    last      bigint NOT NULL,
    PRIMARY KEY (ticket_id, user_id)
);
CREATE INDEX ticket_reads_user ON ticket_reads (user_id);
