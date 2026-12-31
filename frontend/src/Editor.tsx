import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { post, message } from './editor/api'
import { Field, type Status, type Writer } from './editor/Field'
import { Helper, type Panel } from './editor/Helper'
import { headOf, rowsOf, type Property } from './editor/head'
import { PropertyForm } from './editor/PropertyForm'
import { Toolbar } from './editor/Toolbar'
import { UploadDialog } from './editor/UploadDialog'
import { remember } from './cookie'
import { enhance } from './enhance'
import { isShortcut } from './shortcuts'

interface PageData {
  id: number
  base: number
  path: string
  text: string
  saved: string
  cancelURL: string
  messageMode: 'pflicht' | 'freiwillig' | 'aus'
  oldVersion: number
  draft: Draft | null
  upload: boolean
  labelFirst: boolean
  maxMB: number
  nonce: string
  head: Head
  categories: string[]
  addCategory: boolean
}

/** Mit problem bleiben die Eigenschaften im Text stehen. */
interface Head {
  props: Property[] | null
  head: string
  problem: string
}

interface Draft {
  id: number
  base: number
  text: string
  cursor: number
  time: string
  stale: boolean
  diff: string
  head: Head
}

/** So lange nach einer Änderung wird ein Entwurf gesichert. */
const draftDelay = 6000

interface Preview {
  html: string
  props: string
  headings: { level: number; id: string; text: string }[]
}

interface Conflict {
  kind: 'geändert' | 'umbenannt' | 'gelöscht' | 'angelegt'
  id: number
  base: number
  path: string
  url: string
  author: string
  time: string
  message: string
  text: string
  diff: string
}

export function mountEditor(box: HTMLElement) {
  const data = JSON.parse(document.getElementById('w-editor-daten')?.textContent ?? '') as PageData
  createRoot(box).render(<Start page={data} />)
}

/** Gibt es einen Entwurf, steht erst die Wahl an. */
function Start({ page }: { page: PageData }) {
  const [draft, setDraft] = useState(page.draft)
  const [chosen, setChosen] = useState<Draft | null>(null)
  const [error, setError] = useState('')
  if (!draft) return <Editor page={page} />
  if (chosen) {
    return <Editor page={{ ...page, id: draft.id, base: draft.base, text: draft.text, head: draft.head, oldVersion: 0 }} cursor={draft.cursor} fromDraft />
  }
  async function drop() {
    try {
      await post('/-/api/entwurf', { id: draft?.id, path: page.path, drop: true })
      setDraft(null)
    } catch (e) {
      setError(message(e))
    }
  }
  return (
    <section aria-labelledby="w-entwurf">
      <div className="meldung">
        <h2 id="w-entwurf">Du hast hier noch einen Entwurf</h2>
        <p>
          Er wurde am {draft.time} gesichert und noch nicht gespeichert.
          {draft.stale && ' Die Seite hat sich seitdem geändert. Beim Speichern siehst du beide Fassungen.'}
        </p>
      </div>
      {error && (
        <p className="meldung problem" role="alert">
          {error}
        </p>
      )}
      <div className="knoepfe">
        <button type="button" className="knopf" onClick={() => setChosen(draft)}>
          Entwurf weiterbearbeiten
        </button>
        <button type="button" className="knopf zweit" onClick={() => void drop()}>
          Entwurf verwerfen
        </button>
        <a href={page.cancelURL}>Abbrechen</a>
      </div>
      <div className="koepfe entwurf">
        <p>Gespeicherte Seite</p>
        <p>Dein Entwurf</p>
      </div>
      {/* Der Server hat den Text im Vergleich schon entschärft. */}
      <div dangerouslySetInnerHTML={{ __html: draft.diff }} />
    </section>
  )
}

const wide = matchMedia('(min-width: 1100px)')

function Editor({ page, cursor = 0, fromDraft = false }: { page: PageData; cursor?: number; fromDraft?: boolean }) {
  const original = { head: page.head.head, props: page.head.props ?? [] }
  const [body, setBody] = useState(page.text.slice(original.head.length))
  const [rows, setRows] = useState(() => rowsOf(original.props, page.categories))
  const head = headOf(original, rows)
  const text = head + body
  const showForm = !page.head.problem && (rows.length > 0 || page.addCategory) && !/^_wiki\//i.test(page.path)
  const [note, setNote] = useState('')
  const [preview, setPreview] = useState<Preview | null>(null)
  const [conflict, setConflict] = useState<Conflict | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [status, setStatus] = useState<Status>({ undo: false, redo: false, table: false })
  const [panel, setPanel] = useState<Panel | null>(() => (wide.matches && document.documentElement.dataset.verzeichnis !== 'zu' ? 'anhaenge' : null))
  const [incoming, setIncoming] = useState<File[]>([])
  const [filesChanged, setFilesChanged] = useState(0)
  const writer = useRef<Writer>(null)
  const tools = useRef<HTMLDivElement>(null)
  const previewBox = useRef<HTMLDivElement>(null)
  const noteField = useRef<HTMLInputElement>(null)
  const scroll = useRef(0)
  const leaving = useRef(false)
  const dirty = text !== page.saved

  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => {
      if (!leaving.current) e.preventDefault()
    }
    addEventListener('beforeunload', warn)
    return () => removeEventListener('beforeunload', warn)
  }, [dirty])

  // Entwurf sichern: einige Sekunden nach der ersten neuen Änderung und
  // sofort, wenn das Fenster in den Hintergrund geht.
  const [draftState, setDraftState] = useState('')
  const stored = useRef<string | null>(fromDraft ? page.text : null) // zuletzt gesicherter Text
  const latest = useRef(text)
  latest.current = text
  const headLength = useRef(0)
  headLength.current = head.length
  const timer = useRef(0)
  const sending = useRef<Promise<void>>(Promise.resolve())

  function storeDraft() {
    clearTimeout(timer.current)
    timer.current = 0
    const now = latest.current
    if (leaving.current || now === stored.current) return
    const drop = now === page.saved
    if (drop && stored.current === null) return
    const start = headLength.current + (writer.current?.cursor() ?? 0)
    sending.current = sending.current
      .then(() => post('/-/api/entwurf', { id: page.id, base: page.base, path: page.path, text: drop ? '' : now, cursor: start, drop }))
      .then(({ data }) => {
        stored.current = drop ? null : now
        setDraftState(drop ? '' : `Entwurf gesichert um ${(data as { time: string }).time}`)
      })
      .catch((e: unknown) => setDraftState('Entwurf nicht gesichert. ' + message(e)))
  }

  useEffect(() => {
    if (text !== (stored.current ?? page.text) && !timer.current) timer.current = window.setTimeout(storeDraft, draftDelay)
  }, [text])

  useEffect(() => {
    const hidden = () => {
      if (document.visibilityState === 'hidden' && timer.current) storeDraft()
    }
    document.addEventListener('visibilitychange', hidden)
    return () => document.removeEventListener('visibilitychange', hidden)
  }, [])

  // Nach der Vorschau dort weiterschreiben, wo man war. Das Feld bleibt so
  // lange nur verborgen, damit auch das Rückgängigmachen erhalten bleibt.
  const editing = !preview && !conflict
  const started = useRef(false)
  useLayoutEffect(() => {
    if (!editing) return
    if (started.current) writer.current?.show(scroll.current)
    started.current = true
  }, [editing])

  useEffect(() => {
    if (preview && previewBox.current) enhance(previewBox.current)
  }, [preview])

  function choosePanel(next: Panel | null) {
    setPanel(next)
    if (wide.matches) remember('verzeichnis', next ? null : 'zu')
  }

  async function togglePreview() {
    if (preview) return setPreview(null)
    setError('')
    setBusy(true)
    try {
      const { data } = await post('/-/api/vorschau', { path: page.path, text })
      scroll.current = window.scrollY
      setPreview(data as Preview)
      window.scrollTo(0, 0)
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }

  /** over nennt den Stand, den die eigene Fassung bewusst ersetzt. */
  async function save(over?: Conflict) {
    if (busy) return
    if (page.messageMode === 'pflicht' && !note.trim()) {
      setPreview(null)
      setError('Bitte beschreibe kurz, was du geändert hast.')
      noteField.current?.focus()
      return
    }
    setError('')
    setBusy(true)
    // Ein Entwurf, der noch unterwegs ist, käme sonst nach dem Speichern an.
    clearTimeout(timer.current)
    timer.current = 0
    await sending.current
    try {
      const target = over ? { id: over.id, base: over.base } : { id: page.id, base: page.base }
      const { status, data } = await post('/-/api/speichern', { ...target, path: page.path, text, message: note })
      if (status === 409) {
        if (editing) scroll.current = window.scrollY
        setPreview(null)
        stored.current = text // der Server hat ihn als Entwurf gesichert
        setConflict(data as Conflict)
        window.scrollTo(0, 0)
      } else {
        leaving.current = true
        location.assign((data as { url: string }).url)
        return // gesperrt lassen, bis die Seite erscheint
      }
    } catch (e) {
      setError(message(e))
      storeDraft()
    }
    setBusy(false)
  }

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === ']' && isShortcut(e) && editing) choosePanel(panel ? null : 'anhaenge')
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return
      if (e.key === 's') {
        e.preventDefault()
        if (!conflict) void save()
      } else if (e.key === 'p') {
        e.preventDefault()
        if (!conflict && !busy) void togglePreview()
      } else if (e.key === 'f' && editing && !e.defaultPrevented) {
        e.preventDefault()
        writer.current?.search()
      }
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  })

  const problem = error && (
    <p className="meldung problem" role="alert">
      {error}
    </p>
  )

  return (
    <>
      {conflict && (
        <>
          {problem}
          <ConflictView conflict={conflict} own={text} busy={busy} onBack={() => setConflict(null)} onReplace={() => void save(conflict)} />
        </>
      )}
    <form
      hidden={!!conflict}
      onSubmit={(e) => {
        e.preventDefault()
        void save()
      }}
    >
      {page.oldVersion > 0 && (
        <p className="meldung">Du bearbeitest Version {page.oldVersion}. Beim Speichern wird sie zur neuen aktuellen Version.</p>
      )}
      {preview && (
        <div className="vorschau" ref={previewBox}>
          <p className="hilfe">Vorschau, noch nicht gespeichert</p>
          {preview.headings.length > 1 && (
            <details className="verzeichnis klein immer">
              <summary>Auf dieser Seite</summary>
              <ol>
                {preview.headings.map((h) => (
                  <li key={h.id}>
                    <a href={'#' + encodeURIComponent(h.id)}>{h.text}</a>
                  </li>
                ))}
              </ol>
            </details>
          )}
          {/* Der Server hat gefährliche Bestandteile schon entfernt. */}
          <div dangerouslySetInnerHTML={{ __html: preview.props }} />
          <div className="text" dangerouslySetInnerHTML={{ __html: preview.html }} />
        </div>
      )}
      <div hidden={!!preview}>
        {page.head.problem && <p className="meldung">{page.head.problem}</p>}
        {showForm && <PropertyForm rows={rows} canAdd={page.addCategory} onChange={setRows} />}
        <div className="werkzeuge">
          <Toolbar writer={writer} status={status} panel={panel} onPanel={choosePanel} />
          <div ref={tools} className="suche" />
        </div>
        <div className="schreibbereich">
          <Field
            ref={writer}
            text={body}
            cursor={Math.max(0, cursor - original.head.length)}
            nonce={page.nonce}
            tools={tools}
            onText={setBody}
            onStatus={setStatus}
            onFiles={page.upload ? setIncoming : undefined}
          />
          {panel && (
            <Helper
              panel={panel}
              path={page.path}
              labelFirst={page.labelFirst}
              changed={filesChanged}
              writer={writer}
              onPanel={choosePanel}
              onFiles={page.upload ? setIncoming : undefined}
            />
          )}
        </div>
      </div>
      <div className="speicherleiste">
        {problem}
        {page.messageMode !== 'aus' && (
          <input
            ref={noteField}
            type="text"
            value={note}
            maxLength={500}
            aria-label="Änderungsnachricht"
            placeholder={page.messageMode === 'pflicht' ? 'Was hast du geändert?' : 'Was hast du geändert? (freiwillig)'}
            onChange={(e) => setNote(e.target.value)}
          />
        )}
        <div className="knoepfe">
          <button className="knopf" disabled={busy} title="Speichern (Strg + S)">
            Speichern
          </button>
          <button type="button" className="knopf zweit" disabled={busy} title="Vorschau (Strg + P)" onClick={() => void togglePreview()}>
            {preview ? 'Weiter bearbeiten' : 'Vorschau'}
          </button>
          <a href={page.cancelURL}>Abbrechen</a>
          <span className="hilfe" role="status">
            {draftState}
          </span>
        </div>
      </div>
    </form>
      {incoming.length > 0 && (
        <UploadDialog
          files={incoming}
          path={page.path}
          maxMB={page.maxMB}
          onClose={() => {
            setIncoming([])
            writer.current?.focus()
          }}
          onDone={(refs) => {
            setFilesChanged((n) => n + 1)
            writer.current?.insert(refs)
          }}
        />
      )}
    </>
  )
}

const reasons: Record<Conflict['kind'], string> = {
  geändert: 'Die Seite wurde geändert, während du sie bearbeitet hast.',
  umbenannt: 'Die Seite wurde umbenannt, während du sie bearbeitet hast.',
  gelöscht: 'Die Seite wurde gelöscht, während du sie bearbeitet hast.',
  angelegt: 'Eine Seite mit diesem Namen wurde inzwischen angelegt.',
}

interface ConflictProps {
  conflict: Conflict
  own: string
  busy: boolean
  onBack: () => void
  onReplace: () => void
}

function ConflictView({ conflict: c, own, busy, onBack, onReplace }: ConflictProps) {
  const gone = c.kind === 'gelöscht'
  return (
    <section aria-labelledby="w-konflikt">
      <div className="meldung problem" role="alert">
        <h2 id="w-konflikt">Noch nicht gespeichert</h2>
        <p>
          {reasons[c.kind]} {c.kind === 'umbenannt' && <>Sie heißt jetzt „{c.path}“. </>}
          Zuletzt: {c.time}, {c.author}, „{c.message}“.
        </p>
      </div>
      {!gone && (
        <>
          <div className="koepfe">
            <p>Gespeicherte Fassung</p>
            <p>Deine Fassung</p>
          </div>
          <div dangerouslySetInnerHTML={{ __html: c.diff }} />
          <details className="volltext">
            <summary>Gespeicherte Fassung vollständig</summary>
            <pre>{c.text}</pre>
          </details>
        </>
      )}
      <details className="volltext">
        <summary>Deine Fassung vollständig</summary>
        <pre>{own}</pre>
      </details>
      <div className="knoepfe">
        <button type="button" className="knopf" disabled={busy} onClick={onBack}>
          Eigene Fassung weiterbearbeiten
        </button>
        <button type="button" className="knopf zweit" disabled={busy} onClick={onReplace}>
          {gone ? 'Seite mit meiner Fassung wieder anlegen' : 'Gespeicherte Fassung ersetzen'}
        </button>
        {!gone && (
          <a href={c.url} target="_blank" rel="noopener">
            Gespeicherte Fassung in neuem Tab öffnen
          </a>
        )}
      </div>
      <p className="hilfe">Deine Fassung ist als Entwurf gesichert.{!gone && ' Eine ersetzte Fassung bleibt in den Versionen erhalten.'}</p>
    </section>
  )
}
