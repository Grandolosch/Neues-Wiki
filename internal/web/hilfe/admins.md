Alle Einstellungen stehen unter [Einstellungen](/-/einstellungen), geordnet in einen persönlichen Bereich, einen Admin-Bereich und einen Server-Bereich.

## Die ersten Schritte

1. Unter **Anwendungseinstellungen** Name, Beschreibung und Logo eintragen.
2. Unter **Berechtigungen und Registrierung** festlegen, wer lesen, schreiben und sich registrieren darf.
3. Unter **E-Mail-Einstellungen** den Postausgang eintragen. Erst dann funktionieren „Passwort vergessen“ und Benachrichtigungen.
4. Impressum und Datenschutz ausfüllen, wenn das Wiki öffentlich wird.
5. Die [Sicherheitsprüfung](/-/sicherheit) öffnen und abarbeiten, was dort steht.

## Benutzer

In der Benutzerliste setzt du Freigabe und Adminrecht mit einem Klick. Gruppen dienen nur der Übersicht und ändern keine Rechte. Ein Konto ohne Passwort setzt es über „Passwort vergessen“ selbst.

## Eigenschaften und Legende

Eigenschaften stehen am Anfang einer Seite, zum Beispiel Beruf oder Ort. Unter **Eigenschaften und Kartenmodi** bestimmst du, welche es gibt, welche im Verzeichnis als Filter dienen und von Anfang an sichtbar sind und welche das Netz einfärben. Farben und Muster änderst du in der [Legende](/-/legende).

## Seitenleiste

Schnellzugriffe lassen sich ausblenden. Dazu kommt ein eigenes Menü mit Seiten, Webadressen, Symbolen und Trennlinien und auf Wunsch ein Baum aller Seiten.

## Wartung

Die [Wartung](/-/wartung) sucht auf Knopfdruck leere Seiten, fehlerhafte Links und die Seiten, die am meisten fehlen. **Außerhalb geändert** zeigt Dateien im Ordner `daten/seiten`, die nicht im Wiki bearbeitet wurden. Du kannst sie als neue Version übernehmen oder verwerfen.

## Sicherungen

Das Wiki sichert jede Nacht und prüft jede Sicherung. Kopiere den Ordner `sicherungen` regelmäßig auf einen anderen Datenträger. Unter [Herunterladen](/-/herunterladen) bekommst du außerdem alle Seiten als Textdateien.

## Eigene Gestaltung

Im Ordner `daten/anpassung` kannst du zwei Dateien ablegen. Sie wirken nach wenigen Sekunden und bleiben beim Wechsel auf eine neue Fassung erhalten.

- `stil.css` ändert das Aussehen. Die Farben stehen in Variablen, zum Beispiel `:root { --link: #7a2e2e; }`.
- `modul.js` ist ein Zusatzmodul in JavaScript, das auf jeder Seite läuft. Nimm nur Code, dem du vertraust, denn er darf alles, was der angemeldete Benutzer darf.

Dateien von anderen Servern lädt der Browser aus Sicherheitsgründen nicht.

## Wenn niemand mehr hineinkommt

Dieser Befehl im Ordner des Wikis erzeugt einen Anmeldelink für ein Konto und macht es auf Wunsch zum Admin:

```
docker compose exec wiki /wiki zugang name@example.org admin
```
