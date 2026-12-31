// Entscheidet, was beim Abgleich mit jeder Datei geschieht. Hier wird nichts
// gelesen oder geschrieben. Alle Pfade gelten innerhalb des abgeglichenen
// Ordners und lauten hier wie im Wiki, „Ada.md“ und „Ada.dateien/bild.png“.

/** Eine Datei, die schon einmal abgeglichen wurde. */
export interface Entry {
  id: number
  path: string // Name beim letzten Abgleich
  at?: string // hier inzwischen umbenannt
  wiki: string // Inhalt beim letzten Abgleich, wie ihn das Wiki kennt
  local: string // derselbe Inhalt, wie er hier lag
}
export interface Remote {
  id: number
  path: string
  hash: string
  size?: number
}
export interface Local {
  path: string
  hash: string
  size: number
  fresh?: boolean // wird gerade bearbeitet, erst beim nächsten Mal
}
export interface Rights {
  write: boolean
  upload: boolean
  admin: boolean
  maxText: number
  maxFile: number
}
export type Prefer = 'wiki' | 'obsidian'

export interface Push {
  id: number
  path: string
  from: string
  base: string
  content: boolean // der Inhalt ist neu
  gone: boolean // hier gelöscht
  local?: Local
}
export type Step =
  | { do: 'evict'; local: Local } // Platz machen für eine Datei aus dem Wiki
  | { do: 'move'; id: number; from: string; to: string }
  | { do: 'keep'; local: Local } // Fassung von hier beiseitelegen
  | { do: 'pull'; remote: Remote; over?: Local }
  | { do: 'trash'; id: number; local: Local }
export interface Refusal {
  path: string
  why: string
}
export interface Plan {
  notes: Push[] // zuerst: Seiten
  files: Push[] // danach: Anhänge
  steps: Step[] // zuletzt: was hier zu tun ist
  same: Entry[] // schon gleich, nur zu merken
  forget: number[]
  refused: Refusal[]
}

export const key = (path: string) => path.normalize('NFC').toLowerCase()
export const isNote = (path: string) => /\.md$/i.test(path)
export const baseName = (path: string) => path.slice(path.lastIndexOf('/') + 1)

const filesSuffix = '.dateien'

/** Zu welcher Notiz ein Anhang gehört. Leer, wenn er an keiner Stelle dafür liegt. */
export function noteOf(path: string): string {
  const folder = path.slice(0, Math.max(0, path.lastIndexOf('/')))
  if (!key(folder).endsWith(filesSuffix)) return ''
  const note = folder.slice(0, -filesSuffix.length)
  return note === '' || note.endsWith('/') || key(note + '/').includes(filesSuffix + '/') ? '' : note + '.md'
}

export const inFiles = (path: string) => key(path).includes(filesSuffix + '/')

const samePlace = (a: string, b: string) => key(a) === key(b) && baseName(a) === baseName(b)

/** Überträgt Umbenennungen, die Obsidian gemeldet hat, in die Einträge. */
export function follow(entries: Entry[], renames: { from: string; to: string }[]): Entry[] {
  if (renames.length === 0) return entries
  return entries.map((e) => {
    let at = e.at ?? e.path
    for (const r of renames) if (key(r.from) === key(at)) at = r.to
    return at === e.path ? { ...e, at: undefined } : { ...e, at }
  })
}

/** Findet zu jedem Eintrag seine Datei, auch nach einer Umbenennung. */
function match(entries: Entry[], locals: Map<string, Local>) {
  const found = new Map<number, Local>()
  const free = new Map(locals)
  const claim = (e: Entry, path: string) => {
    const l = free.get(key(path))
    if (!l || found.has(e.id)) return
    found.set(e.id, l)
    free.delete(key(path))
  }
  for (const e of entries) if (e.at) claim(e, e.at)
  for (const e of entries) claim(e, e.path)
  // Umbenannt, während Obsidian geschlossen war: Der Inhalt verrät es, wenn
  // er nur einmal fehlt und nur einmal neu ist.
  const count = (hashes: string[]) => hashes.reduce((m, h) => m.set(h, (m.get(h) ?? 0) + 1), new Map<string, number>())
  const lost = entries.filter((e) => !found.has(e.id))
  const missing = count(lost.map((e) => e.local))
  const fresh = count([...free.values()].map((l) => l.hash))
  for (const l of [...free.values()]) {
    if (l.size === 0 || missing.get(l.hash) !== 1 || fresh.get(l.hash) !== 1) continue
    const e = lost.find((e) => e.local === l.hash)
    if (e && isNote(e.path) === isNote(l.path)) claim(e, l.path)
  }
  return { found, free }
}

export function plan(o: { entries: Entry[]; remotes: Remote[]; locals: Local[]; rights: Rights; prefer: Prefer }): Plan {
  const { rights } = o
  const out: Plan = { notes: [], files: [], steps: [], same: [], forget: [], refused: [] }
  const refuse = (path: string, why: string) => void out.refused.push({ path, why })

  const locals = new Map<string, Local>()
  for (const l of o.locals) {
    if (locals.has(key(l.path))) refuse(l.path, 'Eine andere Datei heißt genauso, nur groß oder klein geschrieben.')
    else locals.set(key(l.path), l)
  }
  const { found, free } = match(o.entries, locals)
  const entries = new Map(o.entries.map((e) => [e.id, e]))
  const remoteKeys = new Map(o.remotes.map((r) => [key(r.path), r]))
  const system = (path: string) => key(path).startsWith('_wiki/')

  const may = (path: string) => (isNote(path) ? rights.write : rights.write && rights.upload) && (rights.admin || !system(path))
  // Notizen umbenennen und löschen dürfen nur Admins, Anhänge jeder, der hochladen darf.
  const mayMove = (path: string) => may(path) && (rights.admin || !isNote(path))
  // Den neuen Namen hat im Wiki schon eine andere Datei, die dort auch bleibt.
  const taken = (path: string, id: number) => {
    const other = remoteKeys.get(key(path))
    if (!other || other.id === id) return false
    const known = entries.get(other.id)
    if (!known || key(known.path) !== key(other.path)) return true // liegt dort neu
    const here = found.get(other.id)
    return here ? key(here.path) === key(other.path) : other.hash !== known.wiki || !mayMove(path)
  }
  const push = (p: Push) => {
    if (p.local && p.content && p.local.size > (isNote(p.path) ? rights.maxText : rights.maxFile)) {
      refuse(p.path, 'Die Datei ist zu groß für das Wiki.')
    } else if (!may(p.path)) {
      refuse(p.path, system(p.path) ? 'Systemseiten dürfen nur Admins ändern.' : isNote(p.path) ? 'Du darfst im Wiki nicht schreiben.' : 'Du darfst im Wiki keine Dateien hochladen.')
    } else (isNote(p.path) ? out.notes : out.files).push(p)
  }
  // Heißt die Notiz eines Anhangs im Wiki schon anders als hier, gilt für ihn
  // dort der neue Ordner.
  const remotes = new Map(o.remotes.map((r) => [r.id, r]))
  const noteIds = new Map([...found].filter(([, l]) => isNote(l.path)).map(([id, l]) => [key(l.path), id]))
  const there = (path: string) => {
    const note = isNote(path) ? undefined : remotes.get(noteIds.get(key(noteOf(path))) ?? 0)
    return note ? note.path.slice(0, -3) + filesSuffix + '/' + baseName(path) : path
  }
  const add = (l: Local, id = 0) => push({ id, path: there(l.path), from: '', base: '', content: true, gone: false, local: l })

  const evicted = new Set<string>()
  for (const r of o.remotes) {
    const e = entries.get(r.id)
    if (!e) {
      const l = free.get(key(r.path))
      free.delete(key(r.path))
      if (!l) out.steps.push({ do: 'pull', remote: r })
      else if (l.fresh) continue
      else if (l.hash === r.hash) out.same.push({ id: r.id, path: r.path, wiki: r.hash, local: l.hash })
      else if (o.prefer === 'obsidian' && may(r.path)) push({ id: r.id, path: r.path, from: r.path, base: r.hash, content: true, gone: false, local: l })
      else out.steps.push({ do: 'keep', local: l }, { do: 'pull', remote: r, over: l })
      continue
    }
    let l = found.get(r.id)
    if (l?.fresh && l.hash !== e.local) continue
    if (l && !isNote(l.path) && !samePlace(l.path, r.path) && key(noteOf(l.path)) !== key(noteOf(e.path))) {
      // Ein Anhang wechselt die Notiz: dort neu, hier weg.
      if (mayMove(e.path) && noteOf(l.path)) {
        if (!samePlace(e.path, r.path)) {
          out.steps.push({ do: 'move', id: r.id, from: l.path, to: r.path })
          continue
        }
        free.set(key(l.path), l)
        l = undefined
      } else {
        out.steps.push({ do: 'move', id: r.id, from: l.path, to: r.path })
        continue
      }
    }
    const newer = r.hash !== e.wiki
    if (!l) {
      if (newer || !mayMove(r.path)) out.steps.push({ do: 'pull', remote: r })
      else push({ id: r.id, path: r.path, from: r.path, base: r.hash, content: false, gone: true })
      continue
    }
    const edited = l.hash !== e.local && l.hash !== r.hash
    const movedThere = !samePlace(r.path, e.path)
    const movedHere = !samePlace(l.path, e.path)
    if (l.hash === r.hash && (newer || l.hash !== e.local) && !movedHere && !movedThere) {
      out.same.push({ id: r.id, path: r.path, wiki: r.hash, local: l.hash })
      continue
    }
    const rename = movedHere && !movedThere && mayMove(r.path) && !taken(l.path, r.id)
    if ((movedThere || movedHere) && !rename && !samePlace(l.path, r.path)) {
      const other = free.get(key(r.path))
      if (other && other !== l) {
        free.delete(key(r.path))
        evicted.add(key(r.path))
        out.steps.push({ do: 'evict', local: other })
      }
      out.steps.push({ do: 'move', id: r.id, from: l.path, to: r.path })
    } else if (movedThere && samePlace(l.path, r.path) && !edited && !newer) {
      out.same.push({ ...e, at: undefined, path: r.path }) // an beiden Orten gleich umbenannt
    }
    const path = rename ? there(l.path) : r.path
    if (edited && newer && !isNote(r.path)) {
      out.steps.push({ do: 'keep', local: l }, { do: 'pull', remote: r, over: { ...l, path: r.path } })
    } else if (edited || rename) {
      // Haben beide den Text geändert, führt ihn das Wiki zusammen.
      push({ id: r.id, path, from: r.path, base: e.wiki, content: edited, gone: false, local: l })
    }
    if (newer && !edited && l.hash !== r.hash) out.steps.push({ do: 'pull', remote: r, over: { ...l, path } })
  }

  const alive = new Set(o.remotes.map((r) => r.id))
  for (const e of o.entries) {
    if (alive.has(e.id)) continue
    const l = found.get(e.id)
    if (!l) out.forget.push(e.id)
    else if (l.fresh && l.hash !== e.local) continue
    else if (l.hash === e.local) out.steps.push({ do: 'trash', id: e.id, local: l })
    else if (isNote(l.path) && !remoteKeys.has(key(l.path))) add(l, e.id) // bearbeitet zählt mehr als gelöscht
    else {
      out.forget.push(e.id)
      if (!remoteKeys.has(key(l.path))) free.set(key(l.path), l)
    }
  }

  const notes = new Set([...remoteKeys.keys(), ...locals.keys()].filter(isNote))
  for (const l of free.values()) {
    if (l.fresh) continue
    if (isNote(l.path)) add(l)
    else if (!noteOf(l.path)) refuse(l.path, 'Anhänge liegen direkt im Ordner ihrer Notiz, nicht in einem Unterordner.')
    else if (!notes.has(key(noteOf(l.path)))) refuse(l.path, 'Zu dieser Datei gibt es keine Notiz „' + noteOf(l.path) + '“.')
    else add(l)
  }

  // Wird eine Notiz gelöscht, gehen ihre fehlenden Anhänge im selben Zug mit.
  const dying = new Set(out.notes.filter((p) => p.gone).map((p) => key(p.path)))
  const along = out.files.filter((p) => p.gone && dying.has(key(noteOf(p.path))))
  out.files = out.files.filter((p) => !along.includes(p))
  out.notes.push(...along)
  return out
}
