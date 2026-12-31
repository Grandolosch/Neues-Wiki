import assert from 'node:assert/strict'
import test from 'node:test'
import { type Entry, follow, isNote, key, type Local, noteOf, plan, type Remote, type Rights } from '../obsidian/plan.ts'
import { type Change, emptyMemory, fingerprint, type Folder, type Memory, type Outcome, type Preview, sync, type Wiki } from '../obsidian/sync.ts'

const admin: Rights = { write: true, upload: true, admin: true, maxText: 1e6, maxFile: 1e6 }
const local = (path: string, hash: string): Local => ({ path, hash, size: 1 })
const entry = (id: number, path: string, hash: string): Entry => ({ id, path, wiki: hash, local: hash })
const remote = (id: number, path: string, hash: string): Remote => ({ id, path, hash })

/** Fasst einen Plan so zusammen, dass er in eine Zeile passt. */
function outline(entries: Entry[], remotes: Remote[], locals: Local[], rights = admin, prefer: 'wiki' | 'obsidian' = 'wiki') {
  const p = plan({ entries, remotes, locals, rights, prefer })
  return [
    ...[...p.notes, ...p.files].map((x) => `${x.gone ? 'löschen' : x.content ? 'senden' : 'umbenennen'} ${x.id} ${x.path}`),
    ...p.steps.map((s) => (s.do === 'pull' ? `holen ${s.remote.path}` : s.do === 'move' ? `hier ${s.from} > ${s.to}` : `${s.do} ${s.local.path}`)),
    ...p.same.map((e) => `gleich ${e.path}`),
    ...p.forget.map((id) => `vergessen ${id}`),
    ...p.refused.map((r) => `abgelehnt ${r.path}`),
  ].join(', ')
}

test('jede Lage führt zur richtigen Handlung', () => {
  const e = [entry(1, 'Ada.md', 'a')]
  const cases: [string, Entry[], Remote[], Local[], string][] = [
    ['nichts geändert', e, [remote(1, 'Ada.md', 'a')], [local('Ada.md', 'a')], ''],
    ['hier geändert', e, [remote(1, 'Ada.md', 'a')], [local('Ada.md', 'b')], 'senden 1 Ada.md'],
    ['dort geändert', e, [remote(1, 'Ada.md', 'b')], [local('Ada.md', 'a')], 'holen Ada.md'],
    ['beide gleich geändert', e, [remote(1, 'Ada.md', 'b')], [local('Ada.md', 'b')], 'gleich Ada.md'],
    ['beide verschieden geändert', e, [remote(1, 'Ada.md', 'b')], [local('Ada.md', 'c')], 'senden 1 Ada.md'],
    ['hier gelöscht', e, [remote(1, 'Ada.md', 'a')], [], 'löschen 1 Ada.md'],
    ['hier gelöscht, dort geändert', e, [remote(1, 'Ada.md', 'b')], [], 'holen Ada.md'],
    ['dort gelöscht', e, [], [local('Ada.md', 'a')], 'trash Ada.md'],
    ['dort gelöscht, hier geändert', e, [], [local('Ada.md', 'b')], 'senden 1 Ada.md'],
    ['beide gelöscht', e, [], [], 'vergessen 1'],
    ['hier umbenannt', e, [remote(1, 'Ada.md', 'a')], [local('Eva.md', 'a')], 'umbenennen 1 Eva.md'],
    ['nur groß geschrieben', e, [remote(1, 'Ada.md', 'a')], [local('ADA.md', 'a')], 'umbenennen 1 ADA.md'],
    ['dort umbenannt', e, [remote(1, 'Eva.md', 'a')], [local('Ada.md', 'a')], 'hier Ada.md > Eva.md'],
    ['beide umbenannt, das Wiki gilt', [{ ...e[0]!, at: 'Ida.md' }], [remote(1, 'Eva.md', 'a')], [local('Ida.md', 'a')], 'hier Ida.md > Eva.md'],
    ['Name dort inzwischen vergeben', e, [remote(1, 'Ada.md', 'a'), remote(2, 'Eva.md', 'x')], [local('Eva.md', 'a')], 'holen Eva.md, hier Eva.md > Ada.md'],
    ['Platz schon belegt', e, [remote(1, 'Eva.md', 'a')], [local('Ada.md', 'a'), local('Eva.md', 'x')], 'evict Eva.md, hier Ada.md > Eva.md'],
    ['neu hier und dort', [], [remote(1, 'Ada.md', 'a')], [local('Eva.md', 'x')], 'senden 0 Eva.md, holen Ada.md'],
    ['zuerst schon gleich', [], [remote(1, 'Ada.md', 'a')], [local('Ada.md', 'a')], 'gleich Ada.md'],
    ['zuerst verschieden', [], [remote(1, 'Ada.md', 'a')], [local('Ada.md', 'b')], 'keep Ada.md, holen Ada.md'],
    ['Anhang ohne Notiz', [], [], [local('Ada.dateien/a.png', 'b')], 'abgelehnt Ada.dateien/a.png'],
    ['Anhang beide geändert', [entry(2, 'Ada.dateien/a.png', 'a')], [remote(1, 'Ada.md', 'x'), remote(2, 'Ada.dateien/a.png', 'b')], [local('Ada.dateien/a.png', 'c')], 'holen Ada.md, keep Ada.dateien/a.png, holen Ada.dateien/a.png'],
  ]
  for (const [name, entries, remotes, locals, want] of cases) {
    const order = (s: string) => s.split(', ').sort().join(', ')
    assert.equal(order(outline(entries, remotes, locals)), order(want), name)
  }
  assert.equal(outline([], [remote(1, 'Ada.md', 'a')], [local('Ada.md', 'b')], admin, 'obsidian'), 'senden 1 Ada.md')
})

test('ohne Rechte wird zurückgeholt statt gelöscht', () => {
  const e = [entry(1, 'Ada.md', 'a')]
  const r = [remote(1, 'Ada.md', 'a')]
  const writer = { ...admin, admin: false }
  assert.equal(outline(e, r, [], writer), 'holen Ada.md')
  assert.equal(outline(e, r, [local('Eva.md', 'a')], writer), 'hier Eva.md > Ada.md')
  assert.equal(outline(e, r, [local('Ada.md', 'b')], { ...writer, write: false }), 'abgelehnt Ada.md')
  assert.equal(outline([], [], [local('_wiki/X.md', 'b')], writer), 'abgelehnt _wiki/X.md')
})

test('Umbenennungen werden der Reihe nach verfolgt', () => {
  const list = follow([entry(1, 'A.md', 'x'), entry(2, 'B.md', 'x')], [{ from: 'A.md', to: 'C.md' }, { from: 'B.md', to: 'A.md' }, { from: 'C.md', to: 'B.md' }])
  assert.deepEqual(list.map((e) => e.at), ['B.md', 'A.md'])
  assert.equal(noteOf('Quellen/Brief.dateien/a.png'), 'Quellen/Brief.md')
  assert.equal(noteOf('Brief.dateien/tief/a.png'), '')
})

/** Ein Ordner und ein einfaches Wiki im Speicher. */
class Fake implements Folder, Wiki {
  here = new Map<string, { path: string; text: string; mtime: number }>()
  there = new Map<number, { path: string; text: string }>()
  kept: string[] = []
  asked: Preview[] = []
  memory: Memory = emptyMemory()
  nr = 1
  edit(path: string, text: string) {
    this.here.set(key(path), { path, text, mtime: this.nr++ })
  }
  run(answer = true) {
    return sync({ folder: this, wiki: this, memory: this.memory, save: async () => {}, ask: async (p) => (this.asked.push(p), answer ? { prefer: 'wiki' } : null) })
  }
  async list() {
    return [...this.here.values()].map((f) => ({ path: f.path, mtime: f.mtime, size: f.text.length }))
  }
  async read(path: string) {
    return new TextEncoder().encode(this.here.get(key(path))!.text).buffer as ArrayBuffer
  }
  async write(path: string, data: ArrayBuffer | string, expect: string | null) {
    const now = this.here.get(key(path))
    if (expect === null ? now : !now || (await fingerprint(path, now.text)) !== expect) return false
    this.edit(path, typeof data === 'string' ? data : new TextDecoder().decode(data))
    return true
  }
  async move(from: string, to: string) {
    const f = this.here.get(key(from))!
    this.here.delete(key(from))
    assert.ok(!this.here.has(key(to)), to + ' ist frei')
    this.edit(to, f.text)
  }
  async trash(path: string) {
    this.here.delete(key(path))
  }
  async keep(path: string, data: ArrayBuffer) {
    this.kept.push(path + ' ' + new TextDecoder().decode(data))
    return '_Konflikte/' + path
  }
  async gather() {
    return []
  }
  async state(since: string) {
    const entries = await Promise.all([...this.there].map(async ([id, f]) => ({ id, path: f.path, hash: await fingerprint(f.path, f.text) })))
    return { ...admin, mark: '1', known: since !== '', wiki: '', user: '', plugin: '', entries }
  }
  async texts(ids: number[]) {
    return Promise.all(ids.map(async (id) => ({ id, text: this.there.get(id)!.text, hash: await fingerprint('x.md', this.there.get(id)!.text) })))
  }
  async file(id: number) {
    return new TextEncoder().encode(this.there.get(id)!.text).buffer as ArrayBuffer
  }
  async upload() {
    return ''
  }
  async send(list: Change[]): Promise<Outcome[]> {
    return Promise.all(
      list.map(async (c) => {
        const now = this.there.get(c.id)
        if (now && c.text !== undefined && (await fingerprint(now.path, now.text)) !== c.base) return { state: 'conflict' as const, id: c.id, path: now.path }
        if (c.delete) this.there.delete(c.id)
        else this.there.set(c.id || ++this.nr + 100, { path: c.path, text: c.text ?? now!.text })
        const id = c.id || this.nr + 100
        return { state: 'done' as const, id, path: c.path, hash: c.delete ? '' : await fingerprint(c.path, this.there.get(id)!.text) }
      }),
    )
  }
}

test('Abgleich in beide Richtungen, mit Konflikt und Rückfrage', async () => {
  const f = new Fake()
  f.there.set(1, { path: 'Ada.md', text: 'eins\n' })
  f.edit('Bob.md', 'Bob\r\n')
  await assert.rejects(f.run(false), /abgebrochen/)
  assert.equal(f.here.size + f.there.size, 2, 'ohne Zustimmung geschieht nichts')
  await f.run()
  assert.deepEqual([f.asked[1]!.toWiki, f.asked[1]!.fromWiki], [1, 1])
  assert.equal(f.here.get('ada.md')!.text, 'eins\n')
  assert.deepEqual([...f.there.values()].map((x) => x.text), ['eins\n', 'Bob\n'])

  let r = await f.run()
  assert.equal(r.sent.length + r.received.length, 0, 'Zeilenenden von Windows sind keine Änderung')

  f.edit('Ada.md', 'hier\n')
  f.there.get(1)!.text = 'dort\n'
  r = await f.run()
  assert.equal(f.here.get('ada.md')!.text, 'dort\n')
  assert.deepEqual(f.kept, ['Ada.md hier\n'])

  // Zwei Notizen tauschen im Wiki ihre Namen.
  for (const x of f.there.values()) x.path = x.path === 'Ada.md' ? 'Bob.md' : 'Ada.md'
  await f.run()
  assert.equal(f.here.get('bob.md')!.text, 'dort\n')
  assert.equal(f.here.get('ada.md')!.text, 'Bob\r\n')
  assert.equal(f.asked.length, 2, 'nur der erste Abgleich fragt')

  for (let i = 0; i < 12; i++) f.edit(`Neu ${i}.md`, 'x' + i)
  await f.run()
  for (const p of [...f.here.keys()]) if (isNote(p)) f.here.delete(p)
  await assert.rejects(f.run(false))
  assert.equal(f.asked.at(-1)!.deleteThere.length, 14, 'viele Löschungen brauchen eine Zustimmung')
  assert.equal(f.there.size, 14)
})
