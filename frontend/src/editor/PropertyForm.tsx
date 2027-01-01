import { useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { loadJSON, offerSuggestions } from '../suggest'
import { addValue, same, type Property } from './head'
import { Sign } from './Toolbar'

interface Props {
  rows: Property[]
  canAdd: boolean
  onChange: (rows: Property[]) => void
}

/** Je Kategorie eine Zeile mit entfernbaren Marken und einem Eingabefeld. */
export function PropertyForm({ rows, canAdd, onChange }: Props) {
  return (
    <section className="eigenschaftsfelder" aria-labelledby="w-eigenschaften">
      <h2 id="w-eigenschaften">Eigenschaften</h2>
      {rows.map((row) => (
        <Row key={row.name} row={row} onChange={(values) => onChange(rows.map((r) => (r === row ? { ...r, values } : r)))} />
      ))}
      {canAdd && <NewCategory rows={rows} onAdd={(name) => onChange([...rows, { name, values: [] }])} />}
    </section>
  )
}

function Row({ row, onChange }: { row: Property; onChange: (values: string[]) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const latest = useRef({ row, onChange })
  latest.current = { row, onChange }

  /** Übernimmt sofort, damit Strg + S gleich danach den neuen Stand speichert. */
  function add(text: string) {
    if (input.current) input.current.value = ''
    const { row, onChange } = latest.current
    const next = addValue(row.values, text)
    if (next !== row.values) flushSync(() => onChange(next))
  }

  useEffect(
    () =>
      offerSuggestions<string>(input.current!, {
        min: 1,
        load: async (query, signal) => {
          const found = await loadJSON<string[]>(`/-/api/werte?kategorie=${encodeURIComponent(row.name)}&suche=${encodeURIComponent(query)}`, signal)
          return found.filter((v) => !latest.current.row.values.some((o) => same(o, v)))
        },
        label: (v) => [v],
        choose: add,
      }),
    [],
  )

  return (
    <div className="eigenschaft" role="group" aria-label={row.name}>
      <span className="name">
        <Sign name="list-ul" />
        {row.name}
      </span>
      <div className="marken">
        {row.values.length === 0 && <span className="wert">unbelegt</span>}
        {row.values.map((v) => (
          <span key={v} className="wert">
            {v}
            <button
              type="button"
              aria-label={`${v} entfernen`}
              onClick={() => {
                onChange(row.values.filter((o) => o !== v))
                input.current?.focus()
              }}
            >
              ×
            </button>
          </span>
        ))}
        <span className="vorschlagsfeld">
          <input
            ref={input}
            type="text"
            maxLength={200}
            autoComplete="off"
            aria-label={`${row.name}: Wert hinzufügen`}
            placeholder="Wert ergänzen …"
            onBlur={(e) => add(e.target.value)}
            onKeyDown={(e) => {
              const text = e.currentTarget.value
              if (e.key === 'Enter' || (e.key === ',' && text.trim())) {
                e.preventDefault()
                add(text)
              } else if (e.key === 'Backspace' && !text && row.values.length) {
                onChange(row.values.slice(0, -1))
              } else if (e.key === 's' && (e.ctrlKey || e.metaKey)) {
                add(text)
              }
            }}
          />
        </span>
      </div>
    </div>
  )
}

function NewCategory({ rows, onAdd }: { rows: Property[]; onAdd: (name: string) => void }) {
  const [name, setName] = useState<string | null>(null)
  const [error, setError] = useState('')
  if (name === null) {
    return (
      <button type="button" className="ergaenzen" onClick={() => setName('')}>
        <span aria-hidden="true">＋</span>Eigenschaft hinzufügen
      </button>
    )
  }
  function add() {
    const clean = (name ?? '').trim().replace(/\s+/g, ' ')
    if (!clean || clean.length > 60 || /[:/[\]{}"]/.test(clean)) return setError('Der Name braucht 1 bis 60 Zeichen, ohne : / " und Klammern [ ] { }.')
    if (rows.some((r) => same(r.name, clean))) return setError('Diese Kategorie steht schon im Formular.')
    onAdd(clean)
    setName(null)
    setError('')
  }
  return (
    <div className="neue-kategorie">
      <input
        type="text"
        value={name}
        maxLength={60}
        autoFocus
        aria-label="Name der neuen Kategorie"
        placeholder="Kategorie neu anlegen …"
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            add()
          } else if (e.key === 'Escape') setName(null)
        }}
      />
      <button type="button" className="klein-knopf" onClick={add}>
        Hinzufügen
      </button>
      <p className={error ? 'meldung problem' : 'hilfe'} role={error ? 'alert' : undefined}>
        {error || 'Sie gilt für das ganze Wiki, sobald du die Seite mit einem Wert speicherst.'}
      </p>
    </div>
  )
}
