# Neues Wiki

Ein eigenständiges Wiki: Go, React, PostgreSQL, Artikel als Markdown-Dateien. Es wird in acht Etappen gebaut. Fertig sind **Etappe 1 (Lesen)** und **Etappe 2 (Schreiben und Versionen)**.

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
| Alle Versionen prüfen | `docker compose exec wiki /wiki pruefen` |

Ist Anschluss 8080 schon belegt, `.env.example` nach `.env` kopieren und dort `WIKI_PORT` ändern. Unter Linux muss der Ordner `daten` dem Benutzer aus `WIKI_UID` gehören.

## Auf eine neue Fassung wechseln

1. `docker compose down` ausführen und den Ordner `daten` an einen anderen Ort kopieren.
2. Den neuen Code holen: das Paket über den alten Ordner entpacken oder `git pull`.
3. Fehlt danach etwas in `daten`, die Kopie zurücklegen. Das kann nur beim Wechsel von Etappe 1 mit `git pull` passieren.
4. `docker compose up -d --build` ausführen.

## Der Ordner `daten`

Hier liegt alles, was zum Wiki gehört. Wer ihn kopiert, hat Seiten und Versionen gesichert.

| Teil | Inhalt |
| --- | --- |
| `wiki.yaml` | Einstellungen: Name, Startseite, Seitenarten, Menü, Änderungsnachricht |
| `seiten` | der aktuelle Stand als lesbare Markdown-Dateien |
| `versionen` | der Versionsspeicher, maßgeblich für alle Inhalte. Bitte nicht von Hand ändern |
| `papierkorb` | Dateien, die beim Abgleich verworfen wurden |

Beim ersten Start mit einem leeren Ordner legt das Wiki Beispielseiten an. Liegen schon Dateien in `seiten`, übernimmt es diese als erste Version.

Wer eine Datei in `seiten` mit einem anderen Programm ändert, sieht das nach einigen Sekunden links als „Außerhalb geändert“ und kann es dort als neue Version übernehmen oder verwerfen. Das Wiki überschreibt solche Dateien nie von selbst.

## Was schon geht

- Seiten lesen, mit Wiki-Links, roten Links auf fehlende Seiten und Inhaltsverzeichnis
- Seiten anlegen, bearbeiten mit Vorschau, umbenennen mit Anpassung der Links, löschen
- Warnung, wenn zwei Fenster dieselbe Seite bearbeiten
- Versionen ansehen, vergleichen, zurücknehmen, Herkunft jeder Zeile
- helles und dunkles Design, Handy, Druck

Tastenkürzel: `c` Seite erstellen, `e` bearbeiten, `[` Seitenleiste, Strg + S speichern, Strg + P Vorschau.

Es gibt noch keine Anmeldung. Das Wiki ist deshalb nur auf dem eigenen Rechner erreichbar, und jeder an diesem Rechner darf alles ändern. Konten und automatische Sicherung folgen in Etappe 3. Bis dahin gehören keine unersetzlichen Texte ohne eigene Kopie ins Wiki.

## Aufbau des Codes

| Ordner | Inhalt |
| --- | --- |
| `cmd/wiki` | Programmstart und Messwerkzeug |
| `internal/pages` | Regeln für Seitennamen und Links |
| `internal/markup` | Markdown in sicheres HTML umwandeln |
| `internal/versions` | der Versionsspeicher |
| `internal/textdiff` | Texte vergleichen und zusammenführen |
| `internal/wiki` | speichern, umbenennen, löschen, zurücknehmen, Dateien abgleichen |
| `internal/store` | Zugriffe auf PostgreSQL |
| `internal/web` | Adressen und Seitenvorlagen |
| `beispiele` | Seiten und Einstellungen für ein neues Wiki |
| `frontend` | bewegliche Teile der Oberfläche in React |

## Entwickeln und testen

Mit Go und Node auf dem Rechner:

```
cd frontend && npm ci && npm run build && cd ..
docker run -d --name testdb -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 postgres:18-alpine
WIKI_TESTDATENBANK=postgres://postgres:test@127.0.0.1:55432/postgres go test ./...
```

Ohne `WIKI_TESTDATENBANK` laufen nur die Tests, die keine Datenbank brauchen. Jeder Test räumt danach auf.

## Ladezeit messen

`wiki testdaten -ziel ORDNER` legt 10.000 Seiten an, `wiki messen -adresse URL` ruft 2.000 davon ab. Gemessen am 30.12.2026 mit 10.000 Seiten:

| Messwert | Ziel | Ergebnis |
| --- | --- | --- |
| Antwort des Servers bei 95 % der Aufrufe | unter 50 ms | 1,5 ms |
| Text sichtbar, erster Besuch | unter 400 ms | 48 ms |
| Text sichtbar, viermal langsamerer Prozessor | – | 136 ms |
| JavaScript auf einer Leseseite, komprimiert | höchstens 100 KB | 72 KB |
| Seite speichern | – | 26 ms |

Beim allerersten Einlesen brauchen 10.000 Seiten rund 20 Sekunden, jeder weitere Start unter einer Sekunde.
