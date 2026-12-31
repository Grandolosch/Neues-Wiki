-- Gibt es die Kategorie Beteiligung, zeigt das Verzeichnis anfangs nur ihren
-- Filter. Die anderen schaltet jeder bei Bedarf unter „Mein Konto“ ein.
UPDATE settings SET value = (
    SELECT jsonb_agg(c || jsonb_build_object('Later', lower(c->>'Name') <> 'beteiligung') ORDER BY nr)
    FROM jsonb_array_elements(value) WITH ORDINALITY AS list (c, nr))
WHERE name = 'eigenschaften' AND jsonb_typeof(value) = 'array'
    AND EXISTS (SELECT FROM jsonb_array_elements(value) AS c WHERE lower(c->>'Name') = 'beteiligung');
