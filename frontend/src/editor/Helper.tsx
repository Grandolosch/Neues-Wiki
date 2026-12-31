import { useEffect, useRef, useState, type RefObject } from 'react'
import { findPages, listFiles, message, type Attachment } from './api'
import type { Writer } from './Field'
import { fileRef, pageRef, refKinds, refLabels } from './refs'

export type Panel = 'seiten' | 'anhaenge' | 'hilfe'

interface Props {
  panel: Panel
  path: string
  labelFirst: boolean
  /** Zählt hoch, sobald neue Anhänge da sind. */
  changed: number
  writer: RefObject<Writer | null>
  onPanel: (panel: Panel | null) => void
  onFiles: ((files: File[]) => void) | undefined
}

const titles: Record<Panel, string> = { seiten: 'Seite verlinken', anhaenge: 'Bild oder Anhang', hilfe: 'Kurzhilfe' }

/** Einfügehilfen neben dem Text, auf kleinen Bildschirmen darüber. */
export function Helper(props: Props) {
  const { panel, onPanel } = props
  return (
    <aside className="helfer" aria-label={titles[panel]}>
      <h2>
        {titles[panel]}
        <button type="button" className="klein-knopf" onClick={() => onPanel(null)}>
          Schließen
        </button>
      </h2>
      {panel === 'seiten' && <PagePicker {...props} />}
      {panel === 'anhaenge' && <FilePicker {...props} />}
      {panel === 'hilfe' && <Help labelFirst={props.labelFirst} />}
    </aside>
  )
}

function PagePicker({ labelFirst, writer }: Props) {
  const [query, setQuery] = useState('')
  const [label, setLabel] = useState(() => writer.current?.selected() ?? '')
  const [names, setNames] = useState<string[] | null>(null)
  const [error, setError] = useState('')
  const field = useRef<HTMLInputElement>(null)

  useEffect(() => field.current?.focus(), [])
  useEffect(() => {
    let current = true
    const timer = setTimeout(
      () =>
        findPages(query)
          .then((list) => {
            if (!current) return
            setNames(list)
            setError('')
          })
          .catch((e: unknown) => current && setError(message(e))),
      query ? 150 : 0,
    )
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [query])

  const insert = (name: string) => {
    writer.current?.insert(pageRef(name, label, labelFirst))
    setLabel('')
  }

  return (
    <>
      <input
        ref={field}
        type="search"
        value={query}
        placeholder="Seite suchen"
        aria-label="Seite suchen"
        onChange={(e) => setQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter') return
          e.preventDefault() // sonst speichert Enter die Seite
          if (names?.[0]) insert(names[0])
        }}
      />
      <label>
        Anzeigetext (freiwillig)
        <input type="text" value={label} onChange={(e) => setLabel(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()} />
      </label>
      {error && <p className="meldung problem">{error}</p>}
      {names?.length === 0 && <p className="hilfe">Keine passende Seite.</p>}
      <ul>
        {names?.map((name) => (
          <li key={name}>
            <button type="button" onClick={() => insert(name)}>
              {name}
            </button>
          </li>
        ))}
      </ul>
    </>
  )
}

function FilePicker({ path, changed, writer, onFiles }: Props) {
  const [files, setFiles] = useState<Attachment[] | null>(null)
  const [width, setWidth] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    let current = true
    listFiles(path)
      .then((list) => current && setFiles(list))
      .catch((e: unknown) => current && setError(message(e)))
    return () => {
      current = false
    }
  }, [path, changed])

  return (
    <>
      {onFiles && (
        <label>
          Dateien hochladen
          <input
            type="file"
            multiple
            onChange={(e) => {
              if (e.target.files?.length) onFiles([...e.target.files])
              e.target.value = ''
            }}
          />
        </label>
      )}
      {onFiles && <p className="hilfe">Du kannst Dateien auch in den Text ziehen oder ein Bild einfügen.</p>}
      {error && <p className="meldung problem">{error}</p>}
      {files?.length === 0 && <p className="hilfe">Diese Seite hat noch keine Anhänge.</p>}
      {files?.some((f) => f.kind === 'bild') && (
        <label>
          Höchste Breite in Pixeln (freiwillig){' '}
          <input type="number" min="20" max="2000" step="10" value={width} onChange={(e) => setWidth(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()} />
        </label>
      )}
      <ul>
        {files?.map((f) => (
          <li key={f.name} className={f.thumb ? 'bildwahl' : undefined}>
            {f.thumb && <img src={f.thumb} alt="" loading="lazy" />}
            <div>
              {f.name} <span className="hilfe">{f.size}</span>
              <div className="wahl">
                {refKinds(f.kind).map((kind) => (
                  <button key={kind} type="button" className="klein-knopf" onClick={() => writer.current?.insert(fileRef(f.name, f.kind, kind, Number(width) || 0))}>
                    {refLabels[kind]}
                  </button>
                ))}
              </div>
            </div>
          </li>
        ))}
      </ul>
    </>
  )
}

function Help({ labelFirst }: { labelFirst: boolean }) {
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
    <>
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
    </>
  )
}
