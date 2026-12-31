Texte werden in Markdown geschrieben. Diese Seite zeigt jede Formatierung zusammen mit ihrer Schreibweise. Im Editor fügt die Werkzeugleiste das meiste davon ein.

*[HTML]: Hypertext Markup Language

## Schrift

```
**Fett**, *kursiv*, ***beides***, ~~durchgestrichen~~, ==markiert== und `Code`.
```

**Fett**, *kursiv*, ***beides***, ~~durchgestrichen~~, ==markiert== und `Code`.

Eine Überschrift beginnt mit `##`, `###` oder `####`. Überschriften bilden das Inhaltsverzeichnis. Ein `\` vor einem Zeichen nimmt ihm die Wirkung: \*nicht kursiv\*.

## Links

| Schreibweise | Ergebnis |
| --- | --- |
| `[[Tycho Brahe]]` | [[Tycho Brahe]] |
| `[[Tycho Brahe\|der Astronom]]` | [[Tycho Brahe\|der Astronom]] |
| `[[Johannes Kepler#Prag]]` | [[Johannes Kepler#Prag]] |
| `[Beispiel](https://example.org)` | [Beispiel](https://example.org) |
| `[Planeten](Planeten.csv)` | [Planeten](Planeten.csv), ein Anhang dieser Seite |

In Tabellen steht vor dem senkrechten Strich eines Links ein `\`. Admins können die Schreibweise umstellen, dann steht der Text vor der Seite. Gibt es eine Seite nicht, ist der Link rot: [[Noch nicht geschrieben]].

## Listen

```
1. Erster Punkt
2. Zweiter Punkt
    - Unterpunkt
    - Noch einer

- [x] Erledigt
- [ ] Offen
```

1. Erster Punkt
2. Zweiter Punkt
    - Unterpunkt
    - Noch einer

- [x] Erledigt
- [ ] Offen

## Zitate

```
> Ein Zitat.
>
> > Ein Zitat im Zitat.
```

> Ein Zitat.
>
> > Ein Zitat im Zitat.

## Tabellen

Der Doppelpunkt in der zweiten Zeile legt die Ausrichtung fest.

```
| Name | Ort | Jahr |
| :--- | :---: | ---: |
| [[Tycho Brahe]] | Prag | 1599 |
| [[Johannes Kepler]] | Prag | 1600 |
```

| Name | Ort | Jahr |
| :--- | :---: | ---: |
| [[Tycho Brahe]] | Prag | 1599 |
| [[Johannes Kepler]] | Prag | 1600 |

## Trennlinie

```
---
```

---

## Fußnoten, Belege und Abkürzungen

```
Die Bahn ist eine Ellipse.[^1] So steht es auch in der Quelle.[1] Bei HTML erscheint beim Darüberfahren die Langform.

[^1]: Die Sonne steht in einem der beiden Brennpunkte.
```

Die Bahn ist eine Ellipse.[^1] So steht es auch in der Quelle.[1] Bei HTML erscheint beim Darüberfahren die Langform.

[^1]: Die Sonne steht in einem der beiden Brennpunkte.

Die Abkürzung ist an beliebiger Stelle der Seite festgelegt:

```
*[HTML]: Hypertext Markup Language
```

Eine Zahl wie `[1]` führt zum Eintrag mit dieser Nummer unter der Überschrift „Einzelnachweise“ am Ende der Seite.

## Code

Hinter den drei Zeichen kann die Sprache stehen, mit `zeilen` erscheinen Zeilennummern.

````
```go zeilen
// Gruß an die Welt
func main() {
	fmt.Println("Hallo", 1571)
}
```
````

```go zeilen
// Gruß an die Welt
func main() {
	fmt.Println("Hallo", 1571)
}
```

## Formeln

```
Im Text $T^2 \sim a^3$ und in eigener Zeile:

$$
\frac{T_1^2}{T_2^2} = \frac{a_1^3}{a_2^3}
$$
```

Im Text $T^2 \sim a^3$ und in eigener Zeile:

$$
\frac{T_1^2}{T_2^2} = \frac{a_1^3}{a_2^3}
$$

## Diagramme

````
```mermaid
flowchart LR
    B[Brahe beobachtet] --> D[(Messwerte)] --> K[Kepler rechnet] --> G{{Gesetze}}
```
````

```mermaid
flowchart LR
    B[Brahe beobachtet] --> D[(Messwerte)] --> K[Kepler rechnet] --> G{{Gesetze}}
```

## Farbige Blöcke

Möglich sind `info`, `erfolg`, `warnung`, `gefahr` und `neutral`. Der Titel kann fehlen.

```
:::info Information
Ein Block kann alles enthalten, auch **Listen** und Bilder.
:::

:::erfolg Erfolg
Das hat geklappt.
:::

:::warnung Warnung
Hier ist Vorsicht nötig.
:::

:::gefahr Gefahr
Das lässt sich nicht rückgängig machen.
:::

:::neutral
Ohne Titel und ohne Farbe.
:::
```

:::info Information
Ein Block kann alles enthalten, auch **Listen** und Bilder.
:::

:::erfolg Erfolg
Das hat geklappt.
:::

:::warnung Warnung
Hier ist Vorsicht nötig.
:::

:::gefahr Gefahr
Das lässt sich nicht rückgängig machen.
:::

:::neutral
Ohne Titel und ohne Farbe.
:::

## Hinweiskästen

```
> [!HINWEIS]
> Gut zu wissen.

> [!TIPP] Eigener Titel
> So geht es leichter.

> [!WICHTIG]
> Das sollte niemand übersehen.

> [!WARNUNG]
> Das kann Ärger machen.

> [!VORSICHT]
> Das kann Schaden anrichten.
```

> [!HINWEIS]
> Gut zu wissen.

> [!TIPP] Eigener Titel
> So geht es leichter.

> [!WICHTIG]
> Das sollte niemand übersehen.

> [!WARNUNG]
> Das kann Ärger machen.

> [!VORSICHT]
> Das kann Schaden anrichten.

## Verbergen und einklappen

```
:::spoiler
Der Mörder ist der Gärtner.
:::

:::einklappen Mehr dazu
Längere Nebensachen stören so den Lesefluss nicht.
:::
```

:::spoiler
Der Mörder ist der Gärtner.
:::

:::einklappen Mehr dazu
Längere Nebensachen stören so den Lesefluss nicht.
:::

## Bilder und Anhänge

Bilder und Dateien gehören zu einer Seite. Über „Anhänge“ im Menü oder im Editor lädst du sie hoch. Hinter dem senkrechten Strich steht die höchste Breite in Pixeln, mit `300x200` auch die höchste Höhe. Ein Klick öffnet das ganze Bild. Auch die Schreibweise von Obsidian gilt: `![[Marsbahn.png|300]]` zeigt dasselbe Bild. Was zwischen zwei `%%` steht, erscheint nicht auf der Seite, wohl aber im Quelltext.

```
![Bahn des Mars|300](Marsbahn.png)
```

![Bahn des Mars|300](Marsbahn.png)

Einen Anhang einer anderen Seite erreichst du mit deren Namen davor, Leerzeichen brauchen spitze Klammern: `![Bild](<Tycho Brahe/Porträt 1.jpg>)`.

### Bild mit Rahmen

Das Bild steht rechts, links oder in der Mitte neben dem Text.

```
{{ImageFrame datei="Marsbahn.png" breite=260 position="rechts" titel="In gleichen Zeiten überstreicht die Linie zur Sonne gleiche Flächen."}}
```

{{ImageFrame datei="Marsbahn.png" breite=260 position="rechts" titel="In gleichen Zeiten überstreicht die Linie zur Sonne gleiche Flächen."}}

Weitere Angaben sind `höhe`, `alt` für die Beschreibung, `ausrichtung` für den Text im Rahmen und `adresse="https://…"` statt `datei` für Bilder aus dem Internet. Alle Angaben außer der Datei sind freiwillig.

### Rahmen mit Beschriftung

```
{{Figure titel="Tabelle 1: Zwei Astronomen" breite=360}}
| Name | Geboren |
| --- | ---: |
| Brahe | 1546 |
| Kepler | 1571 |
{{/Figure}}
```

{{Figure titel="Tabelle 1: Zwei Astronomen" breite=360}}
| Name | Geboren |
| --- | ---: |
| Brahe | 1546 |
| Kepler | 1571 |
{{/Figure}}

### Infokasten

Zeilen der Form „Name: Wert“ werden zu einer Tabelle.

```
{{InfoBox titel="Mars" position="rechts"}}
![Bahn des Mars|240](Marsbahn.png)

Umlauf: 687 Tage
Monde: Phobos und Deimos
{{/InfoBox}}
```

{{InfoBox titel="Mars" position="rechts"}}
![Bahn des Mars|240](Marsbahn.png)

Umlauf: 687 Tage
Monde: Phobos und Deimos
{{/InfoBox}}

### Tabelle aus einer Datei

Die Tabelle stammt aus dem Anhang `Planeten.csv`. Sie lässt sich durchsuchen und mit einem Klick auf eine Überschrift sortieren.

```
{{DataTable datei="Planeten.csv" zeilen=5}}
```

{{DataTable datei="Planeten.csv" zeilen=5}}

Mit `spalten="Planet, Monde"` wählst du Spalten aus, mit `namen="Name, Anzahl"` benennst du sie um. Statt einer Datei kann auch eine Tabelle zwischen `{{DataTable}}` und `{{/DataTable}}` stehen.

### Video und Ton

```
{{Video datei="Ton.wav" titel="Ein Kammerton"}}
```

{{Video datei="Ton.wav" titel="Ein Kammerton"}}

Mit `adresse="https://…"` geht es auch mit Videos aus dem Internet und von YouTube. Von dort lädt erst etwas, wenn jemand auf Abspielen klickt. Möglich sind außerdem `breite`, `autostart`, `stumm`, `wiederholen` und `steuerung=nein`.

### Anhänge und Seiten auflisten

`details` reicht von 1 bis 3, `filter` wählt nach Namen aus.

```
{{AttachmentList details=2 filter="*.png, *.csv"}}
```

{{AttachmentList details=2 filter="*.png, *.csv"}}

```
{{PageIndex ordner="Quellen" titel="Alle Quellen"}}
```

{{PageIndex ordner="Quellen" titel="Alle Quellen"}}

Ohne `ordner` erscheinen die Unterseiten der Seite selbst. Mit `art="buchstaben"` ist die Liste nach Anfangsbuchstaben geteilt, mit `überschriften` zeigt sie auch die Überschriften jeder Seite.

## Einzelnachweise

1. Johannes Kepler: Astronomia nova, 1609.
