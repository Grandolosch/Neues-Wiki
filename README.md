# Neues Wiki

Ein eigenständiges Wiki: Go, React, PostgreSQL, Artikel als Markdown-Dateien. Es ist in acht Etappen entstanden: **Etappe 1 (Lesen)**, **Etappe 2 (Schreiben und Versionen)**, **Etappe 3 (Konten und Sicherung)**, **Etappe 4 (Editor und Anhänge)**, **Etappe 5 (Finden)**, **Etappe 6 (Netze und Legende)**, **Etappe 7 (Austausch)** und **Etappe 8 (Verwaltung und Server)**.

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

1. Unter „Einstellungen“ und „Sicherungen“ auf „Jetzt sichern“ klicken. Dann `docker compose down` ausführen und die Ordner `daten` und `sicherungen` an einen anderen Ort kopieren. Bei Etappe 1 und 2 gibt es nur `daten`.
2. Den neuen Code holen: das Paket über den alten Ordner entpacken oder `git pull`.
3. Fehlt danach etwas in `daten`, die Kopie zurücklegen. Das kann nur beim Wechsel von Etappe 1 mit `git pull` passieren.
4. `docker compose up -d --build` ausführen.
5. Vorhandene Seiten bleiben, wie sie sind. Die neue Hilfeseite „Formatierung“ bekommst du, indem du alles aus `beispiele/seiten/_wiki`, das mit `Formatierung` beginnt, nach `daten/seiten/_wiki` kopierst und im Wiki links unter „Außerhalb geändert“ übernimmst.
6. Beim Wechsel von Etappe 1 bis 4: Damit Personen unter ihrem Nachnamen stehen, in `daten/wiki.yaml` unter der Seitenart Person die Zeile `    sortierung: nachname` ergänzen und `docker compose restart wiki` ausführen. Kategorien, die in deinen Seiten schon stehen, übernimmt das Wiki von selbst.
7. Beim Wechsel von Etappe 1 bis 5 vergibt das Wiki beim ersten Start von selbst Farben für alle vorhandenen Werte. Kategorien wie „Schauplatz“, „Herkunftsort“ oder „Wohnort“ gelten dabei als Orte. Prüfe das unter „Einstellungen“ und „Eigenschaften“ in der Spalte „Verwendung“.
8. Beim Wechsel auf Etappe 8 ist nichts von Hand zu tun. Das Wiki bereitet beim ersten Start alle Seiten einmal neu auf. `wiki.yaml` gilt weiter, bis jemand eine Einstellung im Wiki ändert.
9. Seit dem 31.12.2026 zählt für die Einordnung im Verzeichnis auch bei Namen mit Komma das letzte Wort: „N.N., Vogt zu Anholt“ steht unter A. Funktionsadressen des Vorgängersystems wie `/-/index` oder `/Name/history` führen zur passenden Ansicht.

## Umzug auf einen Server

Nötig sind ein Server mit Docker und eine Domain, die schon auf ihn zeigt. Die Anschlüsse 80 und 443 müssen offen sein. Das Zertifikat für HTTPS holt und erneuert Caddy von selbst.

1. Im bisherigen Wiki unter „Einstellungen“ und „Sicherungen“ auf „Jetzt sichern“ klicken und den Namen der neuen Sicherung merken. Danach dort nichts mehr ändern.
2. Den Code auf den Server bringen, mit `git clone` oder dem entpackten Paket, und den ganzen Ordner `sicherungen` hineinkopieren.
3. Auf dem Server im Ordner des Wikis die Vorlage kopieren, `WIKI_DOMAIN` und `DB_PASSWORT` eintragen und bei `WIKI_UID` und `WIKI_GID` die Ausgabe von `id -u` und `id -g`:

   ```
   cp .env.server.example .env
   mkdir -p daten sicherungen
   nano .env
   ```

4. Sicherung zurückspielen und starten:

   ```
   docker compose build
   docker compose run --rm wiki zurueckspielen 2026-12-31_0300
   docker compose up -d
   ```

5. Unter `https://DEINE-DOMAIN` anmelden und unter „Einstellungen“ die „Sicherheitsprüfung“ öffnen. Impressum und Datenschutz ausfüllen.

Mit umgezogen sind Seiten, Versionen, Anhänge, Konten, Kommentare, Einstellungen und eigene Gestaltung. Für ein neues Wiki ohne Umzug entfällt der Befehl `zurueckspielen`. Trage dann vor dem Start `WIKI_ADMIN` ein, sonst bekommt das erste Konto alle Rechte, egal wer es anlegt.

## Der Ordner `daten`

Hier liegen Seiten, Versionen und Einstellungen. Konten, Rechte und Entwürfe stehen in der Datenbank.

| Teil | Inhalt |
| --- | --- |
| `wiki.yaml` | Startwerte und Seitenarten, Zeitzone, größter Anhang, Ortssuche. Was unter „Einstellungen“ geändert ist, geht vor |
| `anpassung` | freiwillig: `stil.css` für eigene Gestaltung, `modul.js` als Zusatzmodul |
| `seiten` | der aktuelle Stand als lesbare Markdown-Dateien. Anhänge liegen daneben im Ordner `Seitenname.dateien` |
| `versionen` | der Versionsspeicher, maßgeblich für alle Inhalte. Bitte nicht von Hand ändern |
| `vorschaubilder` | verkleinerte Bilder, entstehen bei Bedarf neu |
| `papierkorb` | Dateien, die beim Abgleich verworfen wurden |
| `vorher-…` | der Stand vor dem Zurückspielen einer Sicherung |

Beim ersten Start mit einem leeren Ordner legt das Wiki Beispielseiten an. Liegen schon Dateien in `seiten`, übernimmt es diese als erste Version.

Jeder Anhang liegt zweimal auf der Festplatte, einmal in `seiten` und einmal im Versionsspeicher. Auch gelöschte und ersetzte Fassungen bleiben erhalten.

Wer eine Datei in `seiten` mit einem anderen Programm ändert, sieht das nach einigen Sekunden links als „Außerhalb geändert“ und kann es dort als neue Version übernehmen oder verwerfen. Das Wiki überschreibt solche Dateien nie von selbst.

## Was schon geht

- Seiten lesen, mit Wiki-Links, roten Links auf fehlende Seiten und Inhaltsverzeichnis
- Seiten anlegen, bearbeiten mit Vorschau, umbenennen mit Anpassung der Links, löschen
- Editor mit Werkzeugleiste, farbiger Darstellung, Suchen und Ersetzen, Tabellenhilfen und Auswahl von Seiten und Anhängen
- Anhänge mit Versionen, Vorschaubildern und Umbenennen. Dateien lassen sich in den Text ziehen, Bilder direkt einfügen
- Fußnoten, Einzelnachweise, Abkürzungen, farbige Blöcke, Spoiler, Formeln, Diagramme und Code in Farbe
- Einbettungen: Infokasten, Bild mit Rahmen, Tabelle aus CSV, Video, Listen von Anhängen und Unterseiten
- Schnellsuche mit Vorschlägen, die kleine Tippfehler verzeiht, und Volltextsuche auch mit Suchmustern
- Eigenschaften wie Beruf oder Schauplatz, mit Formular im Editor
- Verzeichnis A–Z mit Filtern nach Buchstaben, Eigenschaften und Regionen
- Netz einer Seite neben dem Text und globales Netz aller Seiten, mit Farben nach Eigenschaften
- Legende: jeder Wert hat überall dieselbe Farbe, Orte lassen sich zu Regionen ordnen
- alle Verlinkungen auf eine Seite mit Sprung zur Fundstelle, dazu verlinkte Seiten links in der Leiste
- Kommentare unter den Seiten, mit Antworten und Benachrichtigungen im Wiki
- Support-Tickets, die nur der Absender und die Admins lesen
- persönlicher Bereich mit eigenen Kommentaren, bearbeiteten Seiten und Zählern für Neues
- Entwürfe, die beim Schreiben von selbst gesichert werden
- Warnung, wenn zwei Personen oder Fenster dieselbe Seite bearbeiten
- Versionen ansehen, vergleichen, zurücknehmen, Herkunft jeder Zeile
- helles und dunkles Design, Handy, Druck
- Einstellungen im Wiki: Name, Logo, Symbol, Startseite, eigenes Menü, Seitenbaum, Regeln für Namen, Links und Änderungsnachrichten
- Wartung mit leeren Seiten, fehlerhaften Links und fehlenden Seiten, dazu eine Sicherheitsprüfung
- Alle Seiten als ZIP herunterladen, auf Wunsch mit Kommentaren
- Statistik über Aufrufe, Besucher und Ladezeiten, ohne festzuhalten, wer etwas gelesen hat
- Änderungen als RSS und Atom, Seitenübersicht für Suchmaschinen, die zunächst ausgesperrt sind
- Abgleich mit Obsidian in beide Richtungen, auch mit Bildern und auf mehreren Geräten
- Hilfeseiten für Benutzer und Admins

Die Seite „Formatierung“ in einem neuen Wiki zeigt jede Schreibweise mit Ergebnis.

Tastenkürzel: `/` suchen, `c` Seite erstellen, `e` bearbeiten, `n` Netz der Seite, `[` linke und `]` rechte Spalte. Im Editor gelten, am Mac mit ⌘ statt Strg:

| Kürzel | Wirkung |
| --- | --- |
| Strg + S, Strg + P | speichern, Vorschau |
| Strg + F, Strg + G | suchen, nächster Treffer |
| Strg + B, Strg + I, Strg + Umschalt + S | fett, kursiv, durchgestrichen |
| Strg + K | Link |
| Strg + J | Tabelle einfügen oder ordnen |
| Tab in einer Tabelle | nächste Zelle |

## Eigenschaften und Verzeichnis

Eigenschaften stehen als Angaben am Anfang der Markdown-Datei und lassen sich im Editor über ein Formular ändern:

```
---
Profession: Astronom
Schauplatz: [Hven, Prag]
---
```

Welche Kategorien es gibt, bei welchen Seitenarten das Formular sie zeigt und welche im Verzeichnis als Filter dienen, legen Admins unter „Einstellungen“ und „Eigenschaften“ fest. Nur sie können neue Kategorien anlegen, auch direkt im Editor.

Im Verzeichnis springt ein Linksklick auf einen Buchstaben dorthin, ein Rechtsklick zeigt nur ihn. Alt + Klick auf einen Namen öffnet dessen Verlinkungen. Welche Filter jeder von Anfang an sieht, legen Admins ebenfalls unter „Eigenschaften“ fest. In einem Wiki mit der Kategorie Beteiligung ist es zunächst nur sie. Unter „Mein Konto“ wählt jeder, welche Filter erscheinen, ob das Verzeichnis auch noch nicht angelegte Seiten anbietet und wie die Seitenleiste verlinkte Seiten zusammenfasst.

## Netze

Das Netz-Zeichen oben rechts oder `n` öffnet neben dem Text das Netz der Seite. Unter „Einstellungen“ wählst du die Zahl der Ebenen, die Farben und eines von zehn Modellen für die Anordnung. Ein Klick auf einen Punkt öffnet die Seite, das Netz bleibt dabei offen. Der Trenner zwischen Text und Netz lässt sich ziehen.

„Globales Netz“ links im Menü zeigt alle Seiten. Die Anordnung berechnet der Server im Hintergrund vor und passt sie nach Änderungen an. Ein Klick auf einen Punkt zeigt dort einen Steckbrief mit allen Nachbarn.

## Legende

Neue Werte bekommen von selbst eine Farbe. Admins ändern unter „Legende“ Farbe und Muster, tragen andere Schreibweisen ein („auch: Praha“) und ordnen Orte Regionen zu. Alle Orte einer Region tragen Abstufungen derselben Farbe. Sind sich zwei Farben zu ähnlich, weist die Legende darauf hin und löst das auf Wunsch auf.

Beim Bearbeiten eines Ortes kann ein Admin ihn nachschlagen, um die Region zu übernehmen. Der eingegebene Name geht dann an den Suchdienst von OpenStreetMap, aber nur nach einem Klick auf „Suchen“. Wer das nicht will, setzt in `daten/wiki.yaml` die Zeile `ortssuche: ""` und führt `docker compose restart wiki` aus.

## Kommentare und Support-Tickets

Unter jeder Seite außer Systemseiten können Angemeldete kommentieren und antworten. Eigene Kommentare lassen sich ändern und löschen, Admins dürfen das bei allen. Wer eine Antwort bekommt oder eine kommentierte Seite bearbeitet hat, sieht das als Zahl am Kontosymbol. E-Mails verschickt das Wiki dafür nicht. Mit `ohne_kommentare: true` bei einer Seitenart in `daten/wiki.yaml` entfallen die Kommentare dort.

Kommentare ziehen beim Umbenennen mit um. Nach dem Löschen einer Seite stehen sie unter „Einstellungen“ und „Kommentare“, wo Admins sie einer anderen Seite zuordnen können.

Über „Support-Tickets“ erreichen Benutzer die Admins vertraulich. Admins können antworten, interne Notizen schreiben und ein Ticket als erledigt archivieren. Eine neue Nachricht holt es aus dem Archiv zurück. Ein Gespräch von sich aus beginnen Admins in der Benutzerverwaltung über „Nachricht schreiben“.

## Abgleich mit Obsidian

Die Erweiterung und eine Anleitung liegen im Wiki im persönlichen Bereich unter „Obsidian“ (`/-/obsidian`). Dort legt man für jedes Gerät einen Schlüssel an, der die Rechte des eigenen Kontos hat und sich einzeln entfernen lässt. Ein neues Passwort entwertet alle Schlüssel, ebenso das Zurückspielen einer Sicherung.

Vor dem ersten Abgleich zeigt Obsidian, was geschehen würde. Danach merkt sich jedes Gerät den gemeinsamen Stand und überträgt nur Unterschiede. Änderungen an verschiedenen Stellen einer Seite führt das Wiki zusammen. Bei derselben Stelle gilt das Wiki, die andere Fassung liegt in Obsidian unter `_Konflikte`. Würden mehr als zehn Dateien verschwinden, fragt die Erweiterung vorher. Im Wiki steht jeder Abgleich als „Abgleich mit Obsidian“ im Verlauf und lässt sich zurücknehmen.

Wer schon einen Tresor mit Notizen hat, kann ihn so auch ins Wiki bringen. Benötigt wird Obsidian ab Fassung 1.8.7. Handys erreichen das Wiki erst, wenn es auf einem Server läuft.

Nicht übernommen werden Notizen, deren Eigenschaften am Anfang fehlerhaft sind, und Bilder, die mehrere Notizen benutzen und außerhalb eines Ordners `Name.dateien` liegen. Die Erweiterung nennt sie mit dem Grund.

## Konten und Rechte

| Stufe | Darf zusätzlich |
| --- | --- |
| Besucher | lesen |
| Registriert | kommentieren, Support-Tickets schreiben, Bearbeitungsrechte anfordern |
| Freigegeben | Seiten anlegen und bearbeiten, Anhänge hochladen, Änderungen zurücknehmen |
| Admin | umbenennen, löschen, Systemseiten bearbeiten, Benutzer und Einstellungen verwalten |

Admins finden im Menü oben rechts die Verwaltung. Dort lässt sich auch einstellen, wer lesen und wer Anhänge hochladen darf, ob sich jeder registrieren kann und ob neue Konten sofort freigegeben sind.

E-Mails verschickt das Wiki erst, wenn unter „Einstellungen“ und „E-Mail“ ein Postausgang eingetragen ist. Ohne ihn funktioniert alles bis auf „Passwort vergessen“, das Bestätigen von Adressen und die Benachrichtigungen.

Das Wiki ist voreingestellt nur auf dem eigenen Rechner erreichbar. Im Netz gehört HTTPS davor, sonst sind Passwörter mitlesbar. Das kommt mit dem Umzug auf den Server.

## Sicherung

Jede Nacht um 3 Uhr sichert das Wiki Versionen, Anhänge, Einstellungen, Legende, Konten, Entwürfe, Kommentare, Tickets, Aufrufzahlen und eigene Gestaltung in den Ordner `sicherungen` und spielt die Datenbank zur Probe zurück. War der Rechner aus, holt es das nach dem nächsten Start nach. Sicherungen werden 30 Tage aufgehoben, mindestens aber die letzten sieben. Scheitert eine, sehen Admins das links in der Seitenleiste.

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
| `internal/properties` | Angaben am Anfang einer Seite lesen |
| `internal/catalog` | Überblick im Arbeitsspeicher für Suche, Verzeichnis und Verlinkungen |
| `internal/legend` | Farben, Muster und Regionen |
| `internal/layout` | Anordnung der Netze berechnen |
| `internal/geo` | Orte nachschlagen |
| `internal/wiki` | speichern, umbenennen, löschen, zurücknehmen, Dateien abgleichen |
| `internal/store` | Tabellen und Seiten in PostgreSQL |
| `internal/accounts` | Konten, Rechte, Anmeldung, Entwürfe |
| `internal/talk` | Kommentare, Benachrichtigungen, Support-Tickets |
| `internal/stats` | Aufrufe, Besucher und Ladezeiten zählen |
| `internal/mail` | E-Mails verschicken |
| `internal/backup` | sichern, prüfen, zurückspielen |
| `internal/web` | Adressen und Seitenvorlagen |
| `beispiele` | Seiten und Einstellungen für ein neues Wiki |
| `frontend` | bewegliche Teile der Oberfläche in React |
| `frontend/obsidian` | Erweiterung für Obsidian: `plan.ts` entscheidet, `sync.ts` führt aus, `main.ts` verbindet mit Obsidian |

## Entwickeln und testen

Mit Go und Node auf dem Rechner:

```
cd frontend && npm ci && npm run build && npm test && cd ..
docker run -d --name testdb -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 postgres:18-alpine
WIKI_TESTDATENBANK=postgres://postgres:test@127.0.0.1:55432/postgres go test ./...
```

Ohne `WIKI_TESTDATENBANK` laufen nur die Tests, die keine Datenbank brauchen. Jeder Test räumt danach auf.

## Ladezeit messen

`wiki testdaten -ziel ORDNER` legt 10.000 Seiten an (`-links 5` bestimmt, wie viele Links jede im Schnitt hat), `wiki messen -adresse URL` ruft 2.000 davon ab und misst danach Suche, Verzeichnis, Netze und Legende. Mit `-cookie` misst es als angemeldetes Konto. Gemessen am 31.12.2026 mit 10.000 Seiten:

| Messwert | Ziel | Ergebnis |
| --- | --- | --- |
| Antwort des Servers bei 95 % der Aufrufe | unter 50 ms | 2,2 ms |
| Dasselbe angemeldet, mit 20.000 Kommentaren und 2.000 Tickets im Wiki | unter 50 ms | 3,8 ms, mit Seitenbaum 4,5 ms |
| Vorschlag der Schnellsuche sichtbar | unter 100 ms | 15 bis 30 ms |
| Volltextsuche, Antwort des Servers bei 95 % der Aufrufe | – | 63 ms |
| Verzeichnis filtern, sichtbar | – | 30 bis 60 ms |
| Globales Netz mit 10.495 Punkten und 47.440 Linien sichtbar | – | 1,4 bis 1,7 s |
| Globales Netz ziehen und zoomen, Zeit je Bild: Mitte / 95 % | – | 17 ms / höchstens 27 ms |
| Netz einer Seite mit 2 Ebenen, Antwort des Servers bei 95 % der Aufrufe | – | 54 ms |
| Text sichtbar, erster Besuch | unter 400 ms | 52 ms |
| Text sichtbar, viermal langsamerer Prozessor | – | 196 ms |
| JavaScript auf einer Leseseite, komprimiert | höchstens 100 KB | 87 KB |
| zusätzlich beim ersten Öffnen des Editors | – | 209 KB |
| zusätzlich auf Seiten mit Formeln / Diagrammen | – | 77 KB / 175 KB und mehr |
| zusätzlich beim ersten Öffnen eines Netzes | – | 141 KB |
| Seite speichern | – | 40 bis 50 ms |
| Statistik über ein Jahr mit 450.000 Messungen anzeigen | – | 0,5 s |
| Alle Seiten neu aufbereiten, nach einer Änderung der Linkregeln | – | 4 s |
| Alle Seiten mit 20.000 Kommentaren herunterladen | – | 0,5 s |
| Sichern und prüfen, erstes Mal / danach | – | 6 s / 1 s |

Beim allerersten Einlesen brauchen 10.000 Seiten rund 12 bis 20 Sekunden, jeder weitere Start etwa 1,5 Sekunden. Das Wiki hält alle Texte im Arbeitsspeicher und braucht dafür bei 10.000 Seiten 300 bis 450 MB.

## Fremde Bestandteile

Die Zeichen auf Knöpfen und in Menüs stammen aus [Font Awesome Free](https://fontawesome.com) 5.15.4, Lizenz [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
