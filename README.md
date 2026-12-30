# Neues Wiki

Ein eigenständiges Wiki: Go, React, PostgreSQL, Artikel als Markdown-Dateien. Es wird in acht Etappen gebaut, das hier ist **Etappe 1: Lesen**.

## Starten

Nötig ist nur [Docker Desktop](https://www.docker.com/products/docker-desktop/) (unter Linux Docker mit Compose).

```
docker compose up -d --build
```

Danach steht das Wiki unter <http://localhost:8080>. Der erste Start dauert einige Minuten, weil Docker die Bausteine herunterlädt.

| Zweck | Befehl |
| --- | --- |
| Anhalten | `docker compose down` |
| Protokoll ansehen | `docker compose logs -f wiki` |
| Einstellungen neu laden | `docker compose restart wiki` |

Ist Anschluss 8080 schon belegt, `.env.example` nach `.env` kopieren und dort `WIKI_PORT` ändern.

## Seiten

Jede Seite ist eine Datei in `daten/seiten`. Der Dateiname ist der Seitenname, der Ordner bestimmt die Seitenart. Neue und geänderte Dateien erscheinen nach etwa fünf Sekunden, wenn die Seite im Browser neu geladen wird.

Name, Startseite, Seitenarten und Menü stehen in `daten/wiki.yaml`.

## Was Etappe 1 kann

- Seiten lesen, mit Wiki-Links, roten Links auf fehlende Seiten und Inhaltsverzeichnis
- einfache Verzeichnisse je Seitenart und Ordner
- helles und dunkles Design, Handy, Druck, Quelltext

Es gibt noch keine Anmeldung. Das Wiki ist deshalb nur auf dem eigenen Rechner erreichbar. Bearbeiten und Versionen folgen in Etappe 2, Fußnoten, Formeln und Anhänge in Etappe 4, Suche und Filter in Etappe 5.

## Aufbau des Codes

| Ordner | Inhalt |
| --- | --- |
| `cmd/wiki` | Programmstart und Messwerkzeug |
| `internal/pages` | Regeln für Seitennamen und Links |
| `internal/markup` | Markdown in sicheres HTML umwandeln |
| `internal/index` | Dateien mit der Datenbank abgleichen |
| `internal/store` | Zugriffe auf PostgreSQL |
| `internal/web` | Adressen und Seitenvorlagen |
| `frontend` | bewegliche Teile der Oberfläche in React |

## Entwickeln und testen

Mit Go und Node auf dem Rechner:

```
cd frontend && npm ci && npm run build && cd ..
docker run -d --name testdb -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 postgres:18-alpine
WIKI_TESTDATENBANK=postgres://postgres:test@127.0.0.1:55432/postgres go test ./...
```

Ohne `WIKI_TESTDATENBANK` laufen nur die Tests, die keine Datenbank brauchen. Die Testdatenbank muss leer sein.

## Ladezeit messen

`wiki testdaten -ziel ORDNER` legt 10.000 Seiten an, `wiki messen -adresse URL` ruft 2.000 davon ab. Gemessen am 30.12.2026 mit 10.000 Seiten:

| Messwert | Ziel | Ergebnis |
| --- | --- | --- |
| Antwort des Servers bei 95 % der Aufrufe | unter 50 ms | 1,7 ms |
| Text sichtbar, erster Besuch | unter 400 ms | 48 ms |
| Text sichtbar, viermal langsamerer Prozessor | – | 124 ms |
| JavaScript, komprimiert | höchstens 100 KB | 71 KB |

Beim allerersten Einlesen brauchen 10.000 Seiten rund 14 Sekunden.
