// Führt den Abgleich aus. Von Obsidian selbst ist hier nichts zu sehen,
// deshalb lässt sich alles auch ohne Obsidian prüfen.

import { baseName, type Entry, follow, isNote, key, type Local, type Plan, plan, type Prefer, type Push, type Refusal, type Remote, type Rights } from './plan.ts'

export interface Stat {
  path: string
  mtime: number
  size: number
}

/** Der Ordner in Obsidian. */
export interface Folder {
  list(): Promise<Stat[]>
  read(path: string): Promise<ArrayBuffer>
  /** Schreibt nur, wenn dort noch steht, was erwartet wird. null: noch nichts. */
  write(path: string, data: ArrayBuffer | string, expect: string | null): Promise<boolean>
  move(from: string, to: string): Promise<void>
  trash(path: string): Promise<void>
  /** Legt eine Datei beiseite, wo sie nicht mehr abgeglichen wird. */
  keep(path: string, data: ArrayBuffer): Promise<string>
  /** Räumt eingefügte Bilder zu ihrer Notiz und nennt, was nicht ging. */
  gather(): Promise<Refusal[]>
}

export interface State extends Rights {
  mark: string
  known: boolean
  wiki: string
  user: string
  plugin: string
  entries?: Remote[]
}
export interface Change {
  id: number
  path: string
  from: string
  base: string
  text?: string
  hash?: string
  delete?: boolean
}
export interface Outcome {
  state: 'done' | 'merged' | 'conflict' | 'refused'
  reason?: string
  id?: number
  path?: string
  hash?: string
}

/** Das Wiki. */
export interface Wiki {
  state(since: string): Promise<State>
  texts(ids: number[]): Promise<{ id: number; hash: string; text: string }[]>
  file(id: number): Promise<ArrayBuffer>
  upload(data: ArrayBuffer): Promise<string>
  send(list: Change[]): Promise<Outcome[]>
}

/** Was sich das Gerät von einem Abgleich zum nächsten merkt. */
export interface Memory {
  mark: string
  complete: boolean // der erste Abgleich ist einmal ganz durchgelaufen
  entries: Map<number, Entry>
  remotes: Remote[]
  hashes: Record<string, { mtime: number; size: number; hash: string }>
  renames: { from: string; to: string }[]
}
export const emptyMemory = (): Memory => ({ mark: '', complete: false, entries: new Map(), remotes: [], hashes: {}, renames: [] })

/** Was geschehen würde, zur Bestätigung. */
export interface Preview {
  first: boolean
  toWiki: number
  fromWiki: number
  same: number
  different: number
  deleteHere: string[]
  deleteThere: string[]
  refused: Refusal[]
}
export type Answer = { prefer: Prefer } | null

export interface Report {
  sent: string[]
  received: string[]
  merged: string[]
  conflicts: { path: string; kept: string }[]
  moved: string[]
  deletedHere: string[]
  deletedThere: string[]
  refused: Refusal[]
  later: number
  state: State
}

/** Der Abgleich braucht eine Entscheidung, aber niemand sitzt davor. */
export class NeedsAnswer extends Error {}

// So viele Dateien verschwinden ohne Rückfrage.
const quietDeletes = 10
const batchItems = 200
const batchBytes = 3 << 20

export async function fingerprint(path: string, data: ArrayBuffer | string): Promise<string> {
  const bytes = isNote(path) ? new TextEncoder().encode(typeof data === 'string' ? data.replaceAll('\r\n', '\n') : decode(data)) : typeof data === 'string' ? new TextEncoder().encode(data) : new Uint8Array(data)
  const sum = await crypto.subtle.digest('SHA-256', bytes)
  return Array.from(new Uint8Array(sum), (b) => b.toString(16).padStart(2, '0')).join('')
}

/** Liest einen Text so, wie ihn das Wiki speichert. */
export const decode = (data: ArrayBuffer) => new TextDecoder().decode(data).replaceAll('\r\n', '\n')

export interface Options {
  folder: Folder
  wiki: Wiki
  memory: Memory
  save(): Promise<void>
  ask(p: Preview): Promise<Answer>
  progress?(text: string): void
  /** Dateien, die danach noch geändert wurden, bleiben diesmal liegen. */
  before?: number
}

export async function sync(o: Options): Promise<Report> {
  const m = o.memory
  const say = o.progress ?? (() => {})
  let prefer: Prefer = 'wiki'
  let state!: State

  const refresh = async () => {
    state = await o.wiki.state(m.mark)
    if (!state.known) {
      // Der erste Abgleich, ein anderes Wiki oder eine zurückgespielte Sicherung.
      m.entries = new Map()
      m.complete = false
    }
    if (state.entries) m.remotes = state.entries
    m.mark = state.mark
  }
  const scan = async (): Promise<Local[]> => {
    if (m.renames.length > 0) m.entries = new Map(follow([...m.entries.values()], m.renames.splice(0)).map((e) => [e.id, e]))
    const hashes: Memory['hashes'] = {}
    const out: Local[] = []
    for (const f of await o.folder.list()) {
      const known = m.hashes[f.path]
      let hash = known && known.mtime === f.mtime && known.size === f.size ? known.hash : ''
      if (!hash) {
        try {
          hash = await fingerprint(f.path, await o.folder.read(f.path))
        } catch {
          continue // gerade verschwunden
        }
        if (out.length % 200 === 0) say('Lese Dateien … ' + out.length)
      }
      hashes[f.path] = { mtime: f.mtime, size: f.size, hash }
      out.push({ path: f.path, hash, size: f.size, fresh: o.before !== undefined && f.mtime > o.before })
    }
    m.hashes = hashes
    return out
  }
  const make = async () => plan({ entries: [...m.entries.values()], remotes: m.remotes, locals: await scan(), rights: state, prefer })
  const remember = (e: Entry, drop?: number) => {
    if (drop) m.entries.delete(drop)
    m.entries.set(e.id, e)
  }
  const forget = (id: number) => void m.entries.delete(id)

  say('Frage das Wiki …')
  await refresh()
  let p = await make()
  const preview = look(p, !m.complete)
  if (preview.first || preview.deleteHere.length + preview.deleteThere.length > quietDeletes) {
    const answer = await o.ask(preview)
    if (!answer) throw new NeedsAnswer('Der Abgleich ist abgebrochen, es wurde nichts geändert.')
    prefer = answer.prefer
  }
  const report: Report = { sent: [], received: [], merged: [], conflicts: [], moved: [], deletedHere: [], deletedThere: [], refused: [], later: 0, state }
  const refused = new Map<string, string>()
  const refuse = (list: Refusal[]) => list.forEach((r) => refused.set(r.path, r.why))
  if (state.write && state.upload) refuse(await o.folder.gather())

  // Erst die Seiten, dann die Anhänge, denn die hängen an den Seiten. Danach
  // sagt das Wiki noch einmal, was gilt, und das wird hier übernommen.
  const settle = (p: Plan) => {
    for (const e of p.same) remember(e)
    p.forget.forEach(forget)
  }
  for (const stage of ['notes', 'files'] as const) {
    p = await make()
    settle(p)
    refuse(p.refused)
    if (p[stage].length === 0) continue
    await push(p[stage])
    await refresh()
    await o.save()
  }
  p = await make()
  settle(p)
  await apply(p)
  if (report.later === 0) m.complete = true
  await o.save()
  report.state = state
  report.refused = [...refused].map(([path, why]) => ({ path, why }))
  return report

  async function push(list: Push[]) {
    let batch: { p: Push; c: Change }[] = []
    let bytes = 0
    let done = 0
    const flush = async () => {
      if (batch.length === 0) return
      say(`Sende … ${done} von ${list.length}`)
      const answers = await o.wiki.send(batch.map((b) => b.c))
      for (const [i, b] of batch.entries()) await settled(b.p, answers[i] ?? { state: 'refused', reason: 'Das Wiki hat nicht geantwortet.' })
      batch = []
      bytes = 0
      await o.save()
    }
    for (const p of list) {
      done++
      const c: Change = { id: p.id, path: p.path, from: p.from, base: p.base }
      if (p.gone) c.delete = true
      if (p.content && p.local) {
        const data = await o.folder.read(p.local.path).catch(() => null)
        if (!data || (await fingerprint(p.local.path, data)) !== p.local.hash) {
          report.later++ // inzwischen weitergeschrieben
          continue
        }
        if (isNote(p.path)) c.text = decode(data)
        else c.hash = await o.wiki.upload(data)
        bytes += isNote(p.path) ? data.byteLength : 0
      }
      batch.push({ p, c })
      if (batch.length >= batchItems || bytes >= batchBytes) await flush()
    }
    await flush()
  }

  async function settled(p: Push, a: Outcome) {
    const old = m.entries.get(p.id)
    if (a.state === 'refused') {
      refused.set(p.path, a.reason ?? 'Das Wiki hat die Änderung abgelehnt.')
      return
    }
    if (p.gone) {
      if (a.state === 'conflict') return // dort weiter bearbeitet, kommt gleich zurück
      forget(p.id)
      report.deletedThere.push(p.path)
      return
    }
    const l = p.local!
    if (a.state === 'conflict') {
      if (!a.id) return
      report.conflicts.push({ path: a.path ?? p.path, kept: await o.folder.keep(l.path, await o.folder.read(l.path)) })
      remember({ id: a.id, path: old?.path ?? l.path, at: old ? l.path : undefined, wiki: '', local: l.hash })
      return
    }
    // Nach dem Zusammenführen steht im Wiki mehr als hier. Als letzter
    // gemeinsamer Stand gilt deshalb weiter der alte.
    const wiki = !p.content || a.state === 'merged' ? (old?.wiki ?? p.base) : (a.hash ?? '')
    remember({ id: a.id ?? p.id, path: l.path, wiki, local: p.content ? l.hash : (old?.local ?? l.hash) }, p.id)
    if (a.state === 'merged') report.merged.push(p.path)
    else if (p.content) report.sent.push(p.path)
    else report.moved.push(p.path)
  }

  async function apply(p: Plan) {
    for (const s of p.steps) {
      if (s.do !== 'evict') continue
      const kept = await o.folder.keep(s.local.path, await o.folder.read(s.local.path))
      await o.folder.trash(s.local.path)
      report.conflicts.push({ path: s.local.path, kept })
    }

    // Tauschen zwei Dateien ihre Namen, geht es über einen Zwischennamen.
    const moves = p.steps.filter((s) => s.do === 'move')
    const sources = new Set(moves.map((s) => key(s.from)))
    const at = new Map<number, string>()
    for (const s of moves) {
      if (!moves.some((t) => t !== s && key(t.to) === key(s.from)) || !sources.has(key(s.from))) continue
      const name = baseName(s.from)
      const between = s.from.slice(0, -name.length) + 'Abgleich ' + s.id + ' ' + name
      await o.folder.move(s.from, between)
      at.set(s.id, between)
      const e = m.entries.get(s.id)
      if (e) e.at = between
    }
    for (const s of moves) {
      try {
        await o.folder.move(at.get(s.id) ?? s.from, s.to)
      } catch (err) {
        refused.set(s.to, 'Umbenennen ging hier nicht: ' + (err instanceof Error ? err.message : String(err)))
        continue
      }
      const e = m.entries.get(s.id)
      if (e) Object.assign(e, { path: s.to, at: undefined })
      report.moved.push(s.to)
    }

    for (const s of p.steps) {
      if (s.do !== 'keep') continue
      report.conflicts.push({ path: s.local.path, kept: await o.folder.keep(s.local.path, await o.folder.read(s.local.path)) })
    }

    const pulls = p.steps.filter((s) => s.do === 'pull')
    let done = 0
    const store = async (r: Remote, over: Local | undefined, data: ArrayBuffer | string, hash: string) => {
      if (++done % 50 === 0) {
        say(`Hole … ${done} von ${pulls.length}`)
        if (done % 500 === 0) await o.save()
      }
      const path = over?.path ?? r.path
      let ok = false
      try {
        ok = await o.folder.write(path, data, over?.hash ?? null)
      } catch (err) {
        refused.set(path, 'Schreiben ging hier nicht: ' + (err instanceof Error ? err.message : String(err)))
        return
      }
      if (!ok) {
        report.later++
        return
      }
      const old = m.entries.get(r.id)
      remember({ id: r.id, path: old && over ? old.path : path, at: old && over ? old.at : undefined, wiki: hash, local: await fingerprint(path, data) })
      report.received.push(path)
    }
    if (pulls.length > 0) say(`Hole … 0 von ${pulls.length}`)
    const notes = new Map(pulls.filter((s) => isNote(s.remote.path)).map((s) => [s.remote.id, s]))
    while (notes.size > 0) {
      const ids = [...notes.keys()].slice(0, batchItems)
      const got = await o.wiki.texts(ids)
      if (got.length === 0) {
        report.later += notes.size // dort gerade gelöscht
        break
      }
      for (const t of got) {
        const s = notes.get(t.id)
        notes.delete(t.id)
        if (s) await store(s.remote, s.over, t.text, t.hash)
      }
    }
    for (const s of pulls) {
      if (isNote(s.remote.path)) continue
      const data = await o.wiki.file(s.remote.id)
      await store(s.remote, s.over, data, await fingerprint(s.remote.path, data))
    }

    for (const s of p.steps) {
      if (s.do !== 'trash') continue
      const data = await o.folder.read(s.local.path).catch(() => null)
      if (data && (await fingerprint(s.local.path, data)) !== s.local.hash) {
        report.later++
        continue
      }
      if (data) await o.folder.trash(s.local.path)
      forget(s.id)
      report.deletedHere.push(s.local.path)
    }
  }
}

function look(p: Plan, first: boolean): Preview {
  const pushes = [...p.notes, ...p.files]
  const pulls = p.steps.filter((s) => s.do === 'pull')
  return {
    first,
    toWiki: pushes.filter((s) => !s.gone).length,
    fromWiki: pulls.filter((s) => !s.over).length,
    same: p.same.length,
    different: pulls.filter((s) => s.over).length,
    deleteHere: p.steps.filter((s) => s.do === 'trash').map((s) => s.local.path),
    deleteThere: pushes.filter((s) => s.gone).map((s) => s.path),
    refused: p.refused,
  }
}
