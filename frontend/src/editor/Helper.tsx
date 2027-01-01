import { useEffect, useRef, useState, type RefObject } from 'react'
import { offerSuggestions } from '../suggest'
import { findPages, listFiles, message, type Attachment } from './api'
import type { Writer } from './Field'
import { fileRef, pageRef, type RefKind } from './refs'
import { Sign } from './Toolbar'

interface Props {
  path: string
  id: number
  labelFirst: boolean
  /** Zählt hoch, sobald neue Anhänge da sind. */
  changed: number
  writer: RefObject<Writer | null>
  onFiles: ((files: File[]) => void) | undefined
}

/** Spalte rechts neben dem Text, auf schmalen Bildschirmen darunter. */
export function Helper(props: Props) {
  return (
    <aside className="helfer" aria-label="Anhänge und Links einfügen">
      <FilePicker {...props} />
      <PagePicker {...props} />
    </aside>
  )
}

const ways: [RefKind, string][] = [
  ['link', 'als Link'],
  ['bild', 'als Bild'],
  ['vorschau', 'als Link mit Vorschaubild'],
]

function FilePicker({ path, id, changed, writer, onFiles }: Props) {
  const [files, setFiles] = useState<Attachment[]>([])
  const [name, setName] = useState('')
  const [as, setAs] = useState<RefKind>('link')
  const [absolute, setAbsolute] = useState(false)
  const [width, setWidth] = useState('')
  const [error, setError] = useState('')
  const file = files.find((f) => f.name === name)

  useEffect(() => {
    let current = true
    listFiles(path)
      .then((list) => current && setFiles(list))
      .catch((e: unknown) => current && setError(message(e)))
    return () => {
      current = false
    }
  }, [path, changed])

  function insert() {
    if (!file) return
    // Filme und Tabellen zeigt das Wiki nicht als Bild, sondern als Einbettung.
    const kind = file.kind === 'bild' || as === 'link' ? as : file.kind === 'datei' ? 'link' : 'einbetten'
    writer.current?.insert(fileRef(file.name, file.kind, kind, Number(width) || 0, absolute && id ? `/-/datei/${id}/` : ''))
  }

  return (
    <section>
      <h2>
        Anhänge <Sign name="paperclip" />
      </h2>
      {error && <p className="meldung problem">{error}</p>}
      <select value={name} aria-label="Anhang auswählen" onChange={(e) => setName(e.target.value)}>
        <option value="">Anhang auswählen</option>
        {files.map((f) => (
          <option key={f.name}>{f.name}</option>
        ))}
      </select>
      {file?.thumb && <img src={file.thumb} alt="" />}
      {ways.map(([kind, label]) => (
        <label key={kind}>
          <input type="radio" name="anhangsart" checked={as === kind} onChange={() => setAs(kind)} /> {label}
        </label>
      ))}
      {file?.kind === 'bild' && as !== 'link' && (
        <input
          type="number"
          min="20"
          max="2000"
          step="10"
          value={width}
          aria-label="Höchste Breite in Pixeln, freiwillig"
          placeholder="Breite in Pixeln"
          onChange={(e) => setWidth(e.target.value)}
        />
      )}
      <label>
        <input type="checkbox" checked={absolute} disabled={!id} onChange={(e) => setAbsolute(e.target.checked)} /> absoluten Pfad verwenden
      </label>
      <p>
        <button type="button" className="symbol" disabled={!file} title="In den Editor kopieren" aria-label="Anhang in den Editor kopieren" onClick={insert}>
          <Sign name="paste" />
        </button>
      </p>
      {onFiles && (
        <p className="hinweis">
          Weitere Medien kannst du{' '}
          <label className="hochladen">
            hier hochladen
            <input
              type="file"
              multiple
              onChange={(e) => {
                if (e.target.files?.length) onFiles([...e.target.files])
                e.target.value = ''
              }}
            />
          </label>{' '}
          oder direkt in den Text ziehen.
        </p>
      )}
    </section>
  )
}

function PagePicker({ labelFirst, writer }: Props) {
  const field = useRef<HTMLInputElement>(null)
  useEffect(
    () =>
      offerSuggestions<string>(field.current!, {
        min: 0,
        load: (query) => findPages(query),
        label: (name) => [name],
        choose: (name) => (field.current!.value = name),
      }),
    [],
  )

  /** Ohne Auswahl im Text steht dort der volle Name oder nur sein letzter Teil. */
  const insert = (short: boolean) => () => {
    const name = field.current!.value.trim()
    if (!name) return field.current!.focus()
    const label = writer.current?.selected().trim() || (short ? name.slice(name.lastIndexOf('/') + 1) : '')
    writer.current?.insert(pageRef(name, label, labelFirst))
  }

  return (
    <section>
      <h2>
        WikiLink <Sign name="link" />
      </h2>
      <div className="vorschlagsfeld">
        <input ref={field} type="text" className="auswahl" autoComplete="off" aria-label="Zu verlinkende Seite auswählen" placeholder="Zu verlinkende Seite auswählen" />
      </div>
      <p>
        <button type="button" className="symbol" title="In den Editor kopieren" aria-label="Link in den Editor kopieren" onClick={insert(false)}>
          <Sign name="paste" />
        </button>
        <button type="button" className="symbol" title="In den Editor kopieren und Seitennamen als Linktext verwenden" aria-label="In den Editor kopieren und Seitennamen als Linktext verwenden" onClick={insert(true)}>
          <Sign name="heading" />
        </button>
      </p>
    </section>
  )
}
