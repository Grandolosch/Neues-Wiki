-- Statistik. Gespeichert wird nur, ob jemand angemeldet war, nie wer.
CREATE TABLE stat_days (
    day       date    NOT NULL,
    signed_in boolean NOT NULL,
    views     bigint  NOT NULL,
    visitors  bigint  NOT NULL,
    PRIMARY KEY (day, signed_in)
);

CREATE TABLE stat_pages (
    day       date    NOT NULL,
    signed_in boolean NOT NULL,
    page_id   bigint  NOT NULL,
    views     bigint  NOT NULL,
    PRIMARY KEY (day, signed_in, page_id)
);

-- Alle Abrufe von Seiten, auch die von Suchmaschinen.
CREATE TABLE stat_traffic (
    day      date   PRIMARY KEY,
    browsers bigint NOT NULL,
    bots     bigint NOT NULL,
    errors   bigint NOT NULL
);

-- Ladezeiten in Millisekunden, wie der Browser sie gemessen hat.
CREATE TABLE stat_loads (
    at        timestamptz NOT NULL,
    day       date        NOT NULL,
    signed_in boolean     NOT NULL,
    area      text        NOT NULL,
    path      text        NOT NULL,
    connect   int         NOT NULL,
    server    int         NOT NULL,
    transfer  int         NOT NULL,
    build     int         NOT NULL,
    total     int         NOT NULL
);
CREATE INDEX stat_loads_day ON stat_loads (day);
CREATE INDEX stat_loads_slow ON stat_loads (at) WHERE total >= 1000;
