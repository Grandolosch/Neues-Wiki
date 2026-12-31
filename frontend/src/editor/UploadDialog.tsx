import { useEffect, useRef, useState } from 'react'
import { message, upload } from './api'
import { fileRef, kindByName, refKinds, refLabels, suggestName, type RefKind } from './refs'

interface Props {
  files: File[]
  path: string
  maxMB: number
  onClose: () => void
  onDone: (text: string) => void
}

/** Fragt vor dem Hochladen nach Namen und Art des Verweises. */
export function UploadDialog({ files, path, maxMB, onClose, onDone }: Props) {
  const [names, setNames] = useState(() => files.map((f) => suggestName(f.name, new Date())))
  const [as, setAs] = useState<RefKind | 'nichts'>(() => refKinds(kindByName(names[0]!))[0]!)
  const [width, setWidth] = useState('')
  const [replace, setReplace] = useState(false)
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState('')
  const dialog = useRef<HTMLDialogElement>(null)
  const choices = refKinds(kindByName(names[0]!))
  const tooLarge = files.filter((f) => f.size > maxMB * 1024 * 1024)

  useEffect(() => dialog.current?.showModal(), [])

  async function send() {
    setError('')
    setProgress(0)
    try {
      const done = await upload(path, files.map((file, i) => ({ file, name: names[i]!.trim() || file.name })), replace, setProgress)
      const refs = done.map((f) => {
        const kinds = refKinds(f.kind)
        return fileRef(f.name, f.kind, as !== 'nichts' && kinds.includes(as) ? as : kinds[0]!, Number(width) || 0)
      })
      onClose()
      onDone(as === 'nichts' ? '' : refs.join('\n\n'))
    } catch (e) {
      setError(message(e))
      setProgress(null)
    }
  }

  return (
    <dialog
      ref={dialog}
      className="dialog"
      aria-labelledby="w-hochladen"
      onCancel={(e) => {
        e.preventDefault()
        if (progress === null) onClose()
      }}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void send()
        }}
      >
        <h2 id="w-hochladen">{files.length > 1 ? `${files.length} Dateien hochladen` : 'Datei hochladen'}</h2>
        {names.map((name, i) => (
          <label key={i} className="feld">
            Name
            <input type="text" value={name} required maxLength={150} onChange={(e) => setNames(names.map((n, j) => (j === i ? e.target.value : n)))} />
          </label>
        ))}
        <label className="feld">
          Im Text einfügen als
          <select value={as} onChange={(e) => setAs(e.target.value as RefKind | 'nichts')}>
            {choices.map((kind) => (
              <option key={kind} value={kind}>
                {refLabels[kind]}
              </option>
            ))}
            <option value="nichts">Nur hochladen</option>
          </select>
        </label>
        {['bild', 'rahmen', 'vorschau'].includes(as) && (
          <label className="feld">
            Höchste Breite in Pixeln (freiwillig)
            <input type="number" min="20" max="2000" value={width} onChange={(e) => setWidth(e.target.value)} />
          </label>
        )}
        <p>
          <label>
            <input type="checkbox" checked={replace} onChange={(e) => setReplace(e.target.checked)} /> Datei mit gleichem Namen ersetzen
          </label>
        </p>
        {tooLarge.length > 0 && <p className="meldung problem">Erlaubt sind {maxMB} MB je Datei: {tooLarge.map((f) => f.name).join(', ')}</p>}
        {error && (
          <p className="meldung problem" role="alert">
            {error}
          </p>
        )}
        <div className="knoepfe">
          <button className="knopf" disabled={progress !== null || tooLarge.length > 0}>
            Hochladen
          </button>
          <button type="button" className="knopf zweit" disabled={progress !== null} onClick={onClose}>
            Abbrechen
          </button>
          <span className="hilfe" role="status">
            {progress !== null && (progress < 100 ? `${progress} % übertragen` : 'Wird gespeichert')}
          </span>
        </div>
      </form>
    </dialog>
  )
}
