# Neues Wiki

Ein eigenständiges Wiki: Go, React, PostgreSQL, Artikel als Markdown-Dateien. Es wird in acht Etappen gebaut. Fertig sind **Etappe 1 (Lesen)**, **Etappe 2 (Schreiben und Versionen)** und **Etappe 3 (Konten und Sicherung)**.

## Starten

Nötig ist nur [Docker Desktop](https://www.docker.com/products/docker-desktop/) (unter Linux Docker mit Compose).

```
docker compose up -d --build
```

Danach steht das Wiki unter <http://localhost:8080>. Der erste Start dauert einige Minuten, weil Docker die Bausteine herunterlädt. Lege dann über „Anmelden“ und „Registrieren“ ein Konto an: **Das erste Konto bekommt alle Rechte.**

| Zweck | Befehl |
| --- | --- |
| Anhalten | `docker compose down` |
| Protokoll ansehen | `docker compose logs -f wiki` |
| Einstellungen neu laden | `docker compose restart wiki` |
| Alle Versionen prüfen | `docker compose exec wiki /wiki pruefen` |
| Passwort vergessen, ohne E-Mail-Versand | `docker compose exec wiki /wiki zugang DEINE-ADRESSE` |
| Einem Konto Adminrechte geben | `docker compose exec wiki /wiki zugang DEINE-ADRESSE admin` |

Ist Anschluss 8080 schon belegt, `.env.example` nach `.env` kopieren und dort `WIKI_PORT` ändern. Unter Linux müssen die Ordner `daten` und `sicherungen` dem Benutzer aus `WIKI_UID` gehören.

## Auf eine neue Fassung wechseln

1. Unter „Verwaltung“ und „Sicherungen“ auf „Jetzt sichern“ klicken. Dann `docker compose down` ausführen und die Ordner `daten` und `sicherungen` an einen anderen Ort kopieren. Bei Etappe 1 und 2 gibt es nur `daten`.
2. Den neuen Code holen: das Paket über den alten Ordner entpacken oder `git pull`.
3. Fehlt danach etwas in `daten`, die Kopie zurücklegen. Das kann nur beim Wechsel von Etappe 1 mit `git pull` passieren.
4. `docker compose up -d --build` ausführen.

## Der Ordner `daten`

Hier liegen Seiten, Versionen und Einstellungen. Konten, Rechte und Entwürfe stehen in der Datenbank.

| Teil | Inhalt |
| --- | --- |
| `wiki.yaml` | Einstellungen: Name, Startseite, Seitenarten, Menü, Änderungsnachricht |
| `seiten` | der aktuelle Stand als lesbare Markdown-Dateien |
| `versionen` | der Versionsspeicher, maßgeblich für alle Inhalte. Bitte nicht von Hand ändern |
| `papierkorb` | Dateien, die beim Abgleich verworfen wurden |
| `vorher-…` | der Stand vor dem Zurückspielen einer Sicherung |

Beim ersten Start mit einem leeren Ordner legt das Wiki Beispielseiten an. Liegen schon Dateien in `seiten`, übernimmt es diese als erste Version.

Wer eine Datei in `seiten` mit einem anderen Programm ändert, sieht das nach einigen Sekunden links als „Außerhalb geändert“ und kann es dort als neue Version übernehmen oder verwerfen. Das Wiki überschreibt solche Dateien nie von selbst.

## Was schon geht

- Seiten lesen, mit Wiki-Links, roten Links auf fehlende Seiten und Inhaltsverzeichnis
- Seiten anlegen, bearbeiten mit Vorschau, umbenennen mit Anpassung der Links, löschen
- Entwürfe, die beim Schreiben von selbst gesichert werden
- Warnung, wenn zwei Personen oder Fenster dieselbe Seite bearbeiten
- Versionen ansehen, vergleichen, zurücknehmen, Herkunft jeder Zeile
- helles und dunkles Design, Handy, Druck

Tastenkürzel: `c` Seite erstellen, `e` bearbeiten, `[` Seitenleiste, Strg + S speichern, Strg + P Vorschau.

## Konten und Rechte

| Stufe | Darf zusätzlich |
| --- | --- |
| Besucher | lesen |
| Registriert | Bearbeitungsrechte anfordern |
| Freigegeben | Seiten anlegen und bearbeiten, Änderungen zurücknehmen |
| Admin | umbenennen, löschen, Systemseiten bearbeiten, Benutzer und Einstellungen verwalten |

Admins finden im Menü oben rechts die Verwaltung. Dort lässt sich auch einstellen, wer lesen darf, ob sich jeder registrieren kann und ob neue Konten sofort freigegeben sind.

E-Mails verschickt das Wiki erst, wenn unter „Verwaltung“ und „E-Mail“ ein Postausgang eingetragen ist. Ohne ihn funktioniert alles bis auf „Passwort vergessen“, das Bestätigen von Adressen und die Benachrichtigungen.

Das Wiki ist voreingestellt nur auf dem eigenen Rechner erreichbar. Im Netz gehört HTTPS davor, sonst sind Passwörter mitlesbar. Das kommt mit dem Umzug auf den Server.

## Sicherung

Jede Nacht um 3 Uhr sichert das Wiki Versionen, Einstellungen, Konten und Entwürfe in den Ordner `sicherungen` und spielt die Datenbank zur Probe zurück. War der Rechner aus, holt es das nach dem nächsten Start nach. Sicherungen werden 30 Tage aufgehoben, mindestens aber die letzten sieben. Scheitert eine, sehen Admins das links in der Seitenleiste.

Der Ordner liegt auf derselben Festplatte wie das Wiki. **Kopiere ihn deshalb regelmäßig auf einen anderen Datenträger** oder trage dessen Pfad in `.env` als `WIKI_SICHERUNGEN` ein. Kopiere immer den ganzen Ordner, denn alle Sicherungen teilen sich `inhalte`. Er enthält Adressen, Prüfwerte der Passwörter und das Passwort des Postausgangs und gehört nicht in fremde Hände.

Zurückspielen, auch auf einem neuen Rechner:

```
docker compose stop wiki
docker compose run --rm wiki zurueckspielen 2026-12-31_0300
docker compose up -d
```

Ohne Namen zeigt der Befehl alle vorhandenen Sicherungen. Der bisherige Stand wandert nach `daten/vorher-…`, und alle müssen sich neu anmelden.

## Aufbau des Codes

| Ordner | Inhalt |
| --- | --- |
| `cmd/wiki` | Programmstart und Messwerkzeug |
| `internal/pages` | Regeln für Seitennamen und Links |
| `internal/markup` | Markdown in sicheres HTML umwandeln |
| `internal/versions` | der Versionsspeicher |
| `internal/textdiff` | Texte vergleichen und zusammenführen |
| `internal/wiki` | speichern, umbenennen, löschen, zurücknehmen, Dateien abgleichen |
| `internal/store` | Tabellen und Seiten in PostgreSQL |
| `internal/accounts` | Konten, Rechte, Anmeldung, Entwürfe |
| `internal/mail` | E-Mails verschicken |
| `internal/backup` | sichern, prüfen, zurückspielen |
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

`wiki testdaten -ziel ORDNER` legt 10.000 Seiten an, `wiki messen -adresse URL` ruft 2.000 davon ab. Mit `-cookie` misst es als angemeldetes Konto. Gemessen am 31.12.2026 mit 10.000 Seiten:

| Messwert | Ziel | Ergebnis |
| --- | --- | --- |
| Antwort des Servers bei 95 % der Aufrufe | unter 50 ms | 1,4 ms, angemeldet 1,7 ms |
| Text sichtbar, erster Besuch | unter 400 ms | 44 ms |
| Text sichtbar, viermal langsamerer Prozessor | – | 128 ms |
| JavaScript auf einer Leseseite, komprimiert | höchstens 100 KB | 72 KB |
| Seite speichern | – | 28 ms |
| Sichern und prüfen, erstes Mal / danach | – | 6 s / 1 s |

Beim allerersten Einlesen brauchen 10.000 Seiten rund 20 Sekunden, jeder weitere Start unter einer Sekunde.
