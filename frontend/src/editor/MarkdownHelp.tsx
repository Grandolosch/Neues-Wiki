/** Kurzhilfe zur Schreibweise, liegt unten über dem Text. */
export function MarkdownHelp({ labelFirst, onClose }: { labelFirst: boolean; onClose: () => void }) {
  const entries: [string, string][] = [
    ['Schrift', '**fett** *kursiv* ~~weg~~ ==markiert=='],
    ['Überschrift', '## Überschrift'],
    ['Seite verlinken', labelFirst ? '[[Seite]] oder [[Text|Seite]]' : '[[Seite]] oder [[Seite|Text]]'],
    ['Link ins Internet', '[Text](https://…)'],
    ['Bild, 300 Pixel breit', '![Text|300](bild.png)'],
    ['Listen', '- Punkt\n1. Nummer\n- [ ] Aufgabe'],
    ['Tabelle', '| A | B |\n| --- | --- |\n| 1 | 2 |'],
    ['Fußnote', 'Text[^1]\n\n[^1]: Fußnote'],
    ['Abkürzung', '*[HTML]: Hypertext Markup Language'],
    ['Farbiger Block', ':::info Titel\nText\n:::'],
    ['Kasten', '> [!TIPP] Titel\n> Text'],
    ['Formel', '$a^2$ oder $$a^2$$'],
    ['Einbettung', '{{Video datei="film.mp4"}}'],
  ]
  return (
    <section className="markdown-hilfe" aria-label="Markdown-Syntax">
      <button type="button" className="schliessen" aria-label="Schließen" onClick={onClose}>
        ×
      </button>
      <h2>Markdown-Syntax</h2>
      <dl>
        {entries.map(([name, code]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>
              <code>{code}</code>
            </dd>
          </div>
        ))}
      </dl>
      <p>
        <a href="/_wiki/Formatierung" target="_blank" rel="noopener">
          Alle Formatierungen in neuem Tab
        </a>
      </p>
      <p className="hilfe">
        In einer Tabelle führt Tab zur nächsten Zelle. Mit Escape und dann Tab verlässt du das Schreibfeld über die Tastatur.
      </p>
    </section>
  )
}
