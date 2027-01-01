// Erweiterung für Obsidian: verbindet den Abgleich mit Tresor und Oberfläche.

import { type App, MarkdownView, Modal, normalizePath, Notice, Platform, Plugin, PluginSettingTab, requestUrl, Setting, TFile, TFolder } from 'obsidian'
import { inFiles, isNote, key, noteOf, type Refusal } from './plan.ts'
import { type Answer, type Change, emptyMemory, fingerprint, type Folder, type Memory, NeedsAnswer, type Outcome, type Preview, type Report, type State, sync, type Wiki } from './sync.ts'

interface Settings {
  address: string
  folder: string // Ordner im Tresor, leer: alles
  skip: string // ausgelassene Ordner, einer je Zeile
  minutes: number // 0: nur auf Knopfdruck
  gather: boolean
}
const defaults: Settings = { address: '', folder: '', skip: '', minutes: 5, gather: true }

const keptFolder = '_Konflikte'
const secretKey = 'neues-wiki-schluessel'
const placeKey = 'neues-wiki-geraet'
const quiet = 2 * 60 * 1000 // so lange nach dem Tippen wartet der Abgleich von selbst

export default class WikiSync extends Plugin {
  settings: Settings = defaults
  memory: Memory = emptyMemory()
  busy = false
  last: Report | null = null
  private status: HTMLElement | null = null
  private moving = new Set<string>()
  private lastTry = 0
  private lastRefused = ''
  private tab!: Tab

  async onload() {
    this.settings = { ...defaults, ...((await this.loadData()) as Partial<Settings> | null) }
    this.memory = (await readMemory(this.place())) ?? emptyMemory()
    this.addRibbonIcon('refresh-cw', 'Mit dem Wiki abgleichen', () => void this.run(false))
    this.addCommand({ id: 'abgleichen', name: 'Mit dem Wiki abgleichen', callback: () => void this.run(false) })
    this.addCommand({ id: 'ergebnis', name: 'Ergebnis des letzten Abgleichs zeigen', callback: () => this.showLast() })
    this.addCommand({
      id: 'im-wiki',
      name: 'Diese Notiz im Wiki öffnen',
      checkCallback: (checking) => {
        const path = this.app.workspace.getActiveFile()?.path
        const inside = path && isNote(path) ? this.inside(path) : null
        if (!inside || !this.settings.address) return false
        if (!checking) window.open(this.settings.address + '/' + inside.slice(0, -3).split('/').map(encodeURIComponent).join('/'))
        return true
      },
    })
    this.tab = new Tab(this.app, this)
    this.addSettingTab(this.tab)
    if (!Platform.isMobile) {
      this.status = this.addStatusBarItem()
      this.status.addClass('mod-clickable')
      this.registerDomEvent(this.status, 'click', () => this.showLast())
    }
    this.registerEvent(
      this.app.vault.on('rename', (file, before) => {
        if (!(file instanceof TFile) || this.moving.has(before)) return
        const from = this.inside(before)
        const to = this.inside(file.path)
        if (from === null || to === null || !this.memory.complete) return
        this.memory.renames.push({ from, to })
        void this.remember()
      }),
    )
    this.registerObsidianProtocolHandler('neues-wiki-abgleich', (p) => {
      const address = cleanAddress(p.adresse ?? '')
      const secret = p.schluessel ?? ''
      if (address && secret) new Connect(this.app, address, this.settings.address, () => void this.connect(address, secret)).open()
    })
    this.app.workspace.onLayoutReady(() => {
      this.registerInterval(window.setInterval(() => void this.tick(), 30 * 1000))
      void this.tick()
    })
  }

  secret(): string {
    return (this.app.loadLocalStorage(secretKey) as string | null) ?? ''
  }

  /** Kennung dieses Tresors auf diesem Gerät. Der gemerkte Stand gilt nur hier. */
  private place(): string {
    let id = this.app.loadLocalStorage(placeKey) as string | null
    if (!id) {
      id = crypto.randomUUID()
      this.app.saveLocalStorage(placeKey, id)
    }
    return id
  }

  async change(next: Partial<Settings>) {
    const before = this.settings
    this.settings = { ...before, ...next }
    // In einem anderen Ordner oder Wiki gilt der gemerkte Stand nicht.
    if (before.address !== this.settings.address || before.folder !== this.settings.folder) await this.reset()
    await this.saveData(this.settings)
  }

  async reset() {
    this.memory = emptyMemory()
    await this.remember()
  }

  remember = () => writeMemory(this.place(), this.memory)

  async connect(address: string, secret: string) {
    this.app.saveLocalStorage(secretKey, secret)
    await this.change({ address })
    this.tab.display()
    await this.run(false)
  }

  /** Der Weg innerhalb des abgeglichenen Ordners, null wenn er nicht dazugehört. */
  inside(path: string): string | null {
    const root = this.settings.folder ? normalizePath(this.settings.folder) + '/' : ''
    if (!path.startsWith(root)) return null
    const rest = path.slice(root.length)
    if (rest.split('/').some((p) => p.startsWith('.')) || key(rest).startsWith(key(keptFolder) + '/')) return null
    for (const line of this.settings.skip.split('\n')) {
      const skip = line.trim().replace(/^\/+|\/+$/g, '')
      if (skip && (key(rest) + '/').startsWith(key(skip) + '/')) return null
    }
    return rest
  }

  outside(path: string): string {
    return normalizePath(this.settings.folder ? this.settings.folder + '/' + path : path)
  }

  private async tick() {
    if (!this.settings.minutes || !this.memory.complete || this.busy || Date.now() - this.lastTry < this.settings.minutes * 60 * 1000) return
    await this.run(true)
  }

  /** silent: läuft von selbst und stört nur, wenn es etwas zu sagen gibt. */
  async run(silent: boolean) {
    if (this.busy) {
      if (!silent) new Notice('Der Abgleich läuft schon.')
      return
    }
    if (!this.settings.address || !this.secret()) {
      new Notice('Trage zuerst in den Einstellungen der Erweiterung Adresse und Schlüssel ein.')
      return
    }
    this.busy = true
    this.lastTry = Date.now()
    const notice = silent ? null : new Notice('Abgleich läuft …', 0)
    try {
      for (const leaf of this.app.workspace.getLeavesOfType('markdown')) if (leaf.view instanceof MarkdownView) await leaf.view.save()
      this.last = await sync({
        folder: new Tresor(this, this.moving),
        wiki: new Remote(this.settings.address, this.secret()),
        memory: this.memory,
        save: this.remember,
        ask: (p) => (silent ? Promise.resolve(null) : ask(this.app, p)),
        progress: (text) => {
          this.status?.setText('Wiki: ' + text)
          notice?.setMessage(text)
        },
        before: silent ? Date.now() - quiet : undefined,
      })
      const r = this.last
      const refused = r.refused.map((x) => x.path).join('\n')
      this.status?.setText('Wiki: ' + clock() + (r.refused.length ? `, ${r.refused.length} offen` : ''))
      notice?.hide()
      if (!silent || r.conflicts.length > 0 || refused !== this.lastRefused) {
        if (r.conflicts.length + r.refused.length > 0) new Result(this.app, r).open()
        else if (!silent) new Notice(short(r), 8000)
      }
      this.lastRefused = refused
      const mine = this.manifest.version
      if (!silent && r.state.plugin && r.state.plugin !== mine) new Notice(`Im Wiki liegt die Fassung ${r.state.plugin} dieser Erweiterung, hier läuft ${mine}. Du findest sie dort im persönlichen Bereich unter „Obsidian“.`, 15000)
    } catch (err) {
      notice?.hide()
      const text = err instanceof Error ? err.message : String(err)
      this.status?.setText('Wiki: nicht abgeglichen')
      if (err instanceof NeedsAnswer) {
        if (silent) new Notice('Beim Abgleich mit dem Wiki würden viele Dateien gelöscht oder ersetzt. Starte ihn bitte selbst, dann siehst du, welche.', 15000)
      } else if (!silent) new Notice(text, 15000)
      else console.warn('Abgleich mit dem Wiki:', text)
    } finally {
      this.moving.clear()
      this.busy = false
    }
  }

  showLast() {
    if (this.last) new Result(this.app, this.last).open()
    else new Notice('Seit dem Start von Obsidian wurde noch nicht abgeglichen.')
  }
}

const clock = () => new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })

/** Der abgeglichene Ordner im Tresor. */
class Tresor implements Folder {
  private plugin: WikiSync
  private moving: Set<string>
  private made = new Map<string, string>()

  constructor(plugin: WikiSync, moving: Set<string>) {
    this.plugin = plugin
    this.moving = moving
  }

  private get vault() {
    return this.plugin.app.vault
  }

  private get(path: string): TFile {
    const f = this.vault.getAbstractFileByPath(this.plugin.outside(path))
    if (!(f instanceof TFile)) throw new Error(`„${path}“ ist nicht mehr da.`)
    return f
  }

  list() {
    const out: { path: string; mtime: number; size: number }[] = []
    for (const f of this.vault.getFiles()) {
      const path = this.plugin.inside(f.path)
      if (path !== null && (isNote(path) ? !inFiles(path) : inFiles(path))) out.push({ path, mtime: f.stat.mtime, size: f.stat.size })
    }
    return Promise.resolve(out)
  }

  read(path: string) {
    return this.vault.readBinary(this.get(path))
  }

  async write(path: string, data: ArrayBuffer | string, expect: string | null) {
    if (expect === null) {
      const full = await this.free(path)
      if (!full) return false
      if (typeof data === 'string') await this.vault.create(full, data)
      else await this.vault.createBinary(full, data)
      return true
    }
    const file = this.get(path)
    if (typeof data !== 'string') {
      if ((await fingerprint(path, await this.vault.readBinary(file))) !== expect) return false
      await this.vault.modifyBinary(file, data)
      return true
    }
    const now = await this.vault.read(file)
    if ((await fingerprint(path, now)) !== expect) return false
    let ok = true
    await this.vault.process(file, (text) => ((ok = text === now) ? data : text))
    return ok
  }

  async move(from: string, to: string) {
    const file = this.get(from)
    const target = await this.free(to, file)
    if (!target) throw new Error('Der Name ist schon vergeben.')
    this.moving.add(file.path)
    const folder = file.parent
    await this.vault.rename(file, target)
    await this.sweep(folder)
  }

  async trash(path: string) {
    const file = this.get(path)
    const folder = file.parent
    await this.vault.trash(file, false) // landet im Ordner .trash des Tresors
    await this.sweep(folder)
  }

  /** Entfernt Ordner, die durch den Abgleich leer geworden sind. */
  private async sweep(folder: TFolder | null) {
    while (folder && !folder.isRoot() && folder.children.length === 0 && folder.path !== normalizePath(this.plugin.settings.folder || '/')) {
      const up: TFolder | null = folder.parent
      await this.vault.delete(folder)
      this.made.clear()
      folder = up
    }
  }

  async keep(path: string, data: ArrayBuffer) {
    const now = new Date()
    const two = (n: number) => String(n).padStart(2, '0')
    const stamp = `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())} ${two(now.getHours())}.${two(now.getMinutes())}`
    const dot = path.lastIndexOf('.')
    for (let i = 1; ; i++) {
      const name = `${keptFolder}/${path.slice(0, dot)} (${stamp}${i > 1 ? ' ' + i : ''})${path.slice(dot)}`
      const full = await this.free(name)
      if (!full) continue
      await this.vault.createBinary(full, data)
      return full
    }
  }

  /** Legt fehlende Ordner an und meldet mit null, wenn der Name vergeben ist. */
  private async free(path: string, self?: TFile): Promise<string | null> {
    const parts = this.plugin.outside(path).split('/')
    const name = parts.pop()!
    let folder = this.vault.getRoot()
    for (const part of parts) {
      const next = folder.children.find((c): c is TFolder => c instanceof TFolder && key(c.name) === key(part))
      folder = next ?? (await this.vault.createFolder(folder.isRoot() ? part : folder.path + '/' + part))
    }
    const taken = folder.children.find((c) => key(c.name) === key(name))
    if (taken && taken !== self) return null
    return folder.isRoot() ? name : folder.path + '/' + name
  }

  /**
   * Obsidian legt eingefügte Bilder dort ab, wo es eingestellt ist. Das Wiki
   * erwartet sie im Ordner ihrer Notiz, deshalb ziehen sie dorthin um. Obsidian
   * passt die Verweise dabei an.
   */
  async gather(): Promise<Refusal[]> {
    if (!this.plugin.settings.gather) return []
    const { metadataCache, fileManager } = this.plugin.app
    const users = new Map<string, string[]>()
    for (const [note, targets] of Object.entries(metadataCache.resolvedLinks)) {
      const from = this.plugin.inside(note)
      if (from === null || !isNote(note)) continue
      for (const target of Object.keys(targets)) {
        const path = this.plugin.inside(target)
        if (isNote(target) || (path !== null && noteOf(path)) || /\.(canvas|base)$/i.test(target)) continue
        users.set(target, [...(users.get(target) ?? []), from])
      }
    }
    const left: Refusal[] = []
    for (const [target, notes] of users) {
      const file = this.vault.getAbstractFileByPath(target)
      if (!(file instanceof TFile)) continue
      if (notes.length > 1) {
        left.push({ path: target, why: `Mehrere Notizen benutzen diese Datei: ${notes.slice(0, 3).join(', ')}. Lege sie in den Ordner einer davon, zum Beispiel „${notes[0]!.slice(0, -3)}.dateien“.` })
        continue
      }
      const folder = notes[0]!.slice(0, -3) + '.dateien/'
      const dot = file.name.lastIndexOf('.')
      for (let i = 1; i < 100; i++) {
        const to = await this.free(folder + (i > 1 ? `${file.name.slice(0, dot)}-${i}${file.name.slice(dot)}` : file.name))
        if (!to) continue
        await fileManager.renameFile(file, to)
        break
      }
    }
    return left
  }
}

/** Das Wiki über das Netz. */
class Remote implements Wiki {
  private base: string
  private headers: Record<string, string>

  constructor(address: string, secret: string) {
    this.base = address + '/-/api/abgleich'
    this.headers = { Authorization: 'Bearer ' + secret }
  }

  private async call(path: string, body?: string | ArrayBuffer) {
    let r
    try {
      r = await requestUrl({ url: this.base + path, method: body === undefined ? 'GET' : 'POST', headers: this.headers, body, contentType: typeof body === 'string' ? 'application/json' : 'application/octet-stream', throw: false })
    } catch {
      throw new Error('Das Wiki ist nicht erreichbar. Läuft es, und stimmt die Adresse?')
    }
    if (r.status < 200 || r.status > 299) {
      let why = ''
      try {
        why = (r.json as { error?: string }).error ?? ''
      } catch {
        // keine Antwort des Wikis, sondern von etwas davor
      }
      throw new Error(why || `Das Wiki antwortet nicht wie erwartet (Status ${r.status}). Stimmt die Adresse?`)
    }
    return r
  }

  async state(since: string) {
    const s = (await this.call('?seit=' + encodeURIComponent(since))).json as State
    if (!s.mark) throw new Error('Unter dieser Adresse antwortet kein passendes Wiki.')
    return s
  }
  async texts(ids: number[]) {
    return (await this.call('/texte', JSON.stringify(ids))).json as { id: number; hash: string; text: string }[]
  }
  async file(id: number) {
    return (await this.call('/datei/' + id)).arrayBuffer
  }
  async upload(data: ArrayBuffer) {
    return ((await this.call('/datei', data)).json as { hash: string }).hash
  }
  async send(list: Change[]) {
    return (await this.call('', JSON.stringify(list))).json as Outcome[]
  }
}

// Der gemerkte Stand gehört zu diesem Gerät. Läge er im Tresor, käme er mit
// einem anderen Abgleichdienst auf andere Geräte und wäre dort falsch.
const store = <T>(mode: IDBTransactionMode, use: (s: IDBObjectStore) => IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    const open = indexedDB.open('neues-wiki-abgleich', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('stand')
    open.onerror = () => reject(open.error ?? new Error('Der Speicher für den Abgleich ist gesperrt.'))
    open.onsuccess = () => {
      const tx = open.result.transaction('stand', mode)
      const r = use(tx.objectStore('stand'))
      tx.oncomplete = () => {
        open.result.close()
        resolve(r.result)
      }
      tx.onerror = tx.onabort = () => {
        open.result.close()
        reject(tx.error ?? new Error('Der Stand des Abgleichs ließ sich nicht speichern.'))
      }
    }
  })
const readMemory = (place: string) => store<Memory | undefined>('readonly', (s) => s.get(place) as IDBRequest<Memory | undefined>)
const writeMemory = async (place: string, m: Memory) => void (await store('readwrite', (s) => s.put(m, place)))

const cleanAddress = (text: string) => {
  try {
    const u = new URL(text.trim())
    return u.protocol === 'http:' || u.protocol === 'https:' ? u.origin : ''
  } catch {
    return ''
  }
}

const files = (n: number) => (n === 1 ? '1 Datei' : n + ' Dateien')

function short(r: Report): string {
  const parts = [
    r.sent.length + r.merged.length && files(r.sent.length + r.merged.length) + ' ins Wiki',
    r.received.length && files(r.received.length) + ' aus dem Wiki',
    r.moved.length && files(r.moved.length) + ' umbenannt',
    r.deletedHere.length && files(r.deletedHere.length) + ' hier gelöscht',
    r.deletedThere.length && files(r.deletedThere.length) + ' im Wiki gelöscht',
    r.later && files(r.later) + ' beim nächsten Mal',
  ].filter(Boolean)
  return parts.length === 0 ? 'Alles ist auf demselben Stand.' : 'Abgeglichen: ' + parts.join(', ') + '.'
}

function list(el: HTMLElement, title: string, items: string[]) {
  if (items.length === 0) return
  el.createEl('p', { text: title })
  const ul = el.createEl('ul', { cls: 'neues-wiki-liste' })
  for (const i of items.slice(0, 200)) ul.createEl('li', { text: i })
  if (items.length > 200) ul.createEl('li', { text: `und ${items.length - 200} weitere` })
}

class Result extends Modal {
  private r: Report
  constructor(app: App, r: Report) {
    super(app)
    this.r = r
  }
  onOpen() {
    const { r, contentEl } = this
    this.setTitle('Abgleich mit dem Wiki')
    contentEl.createEl('p', { text: short(r) })
    list(contentEl, 'An derselben Stelle geändert. In der Notiz steht jetzt die Fassung aus dem Wiki, deine liegt daneben:', r.conflicts.map((c) => `${c.path}: ${c.kept}`))
    list(contentEl, 'Nicht übernommen:', r.refused.map((x) => `${x.path}: ${x.why}`))
    list(contentEl, 'Zusammengeführt, beide Änderungen sind enthalten:', r.merged)
    list(contentEl, 'Ins Wiki:', r.sent)
    list(contentEl, 'Aus dem Wiki:', r.received)
    list(contentEl, 'Umbenannt:', r.moved)
    list(contentEl, 'Hier gelöscht, liegt im Ordner .trash:', r.deletedHere)
    list(contentEl, 'Im Wiki gelöscht, lässt sich dort zurücknehmen:', r.deletedThere)
  }
}

class Connect extends Modal {
  constructor(app: App, address: string, before: string, go: () => void) {
    super(app)
    this.setTitle('Mit diesem Wiki verbinden?')
    this.contentEl.createEl('p', { text: address })
    this.contentEl.createEl('p', { text: 'Das Wiki bekommt damit Zugriff auf die Notizen, die du abgleichst. Bestätige nur, wenn du die Verbindung gerade selbst in deinem Wiki begonnen hast.' })
    if (before && before !== address) this.contentEl.createEl('p', { text: 'Bisher ist dieser Tresor mit ' + before + ' verbunden.' })
    new Setting(this.contentEl)
      .addButton((b) => b.setButtonText('Abbrechen').onClick(() => this.close()))
      .addButton((b) =>
        b
          .setButtonText('Verbinden')
          .setCta()
          .onClick(() => {
            this.close()
            go()
          }),
      )
  }
}

const ask = (app: App, p: Preview) =>
  new Promise<Answer>((resolve) => {
    const modal = new Modal(app)
    const el = modal.contentEl
    let answer: Answer = null
    modal.onClose = () => resolve(answer)
    const button = (text: string, prefer: 'wiki' | 'obsidian', main: boolean) => {
      const b = buttons.createEl('button', { text, cls: main ? 'mod-cta' : '' })
      b.onclick = () => {
        answer = { prefer }
        modal.close()
      }
    }
    modal.setTitle(p.first ? 'Erster Abgleich' : 'Viele Dateien würden gelöscht')
    el.createEl('p', { text: 'Bisher ist nichts geändert. Das würde geschehen:' })
    const ul = el.createEl('ul')
    ul.createEl('li', { text: files(p.toWiki) + ' von hier ins Wiki' })
    ul.createEl('li', { text: files(p.fromWiki) + ' aus dem Wiki hierher' })
    if (p.same) ul.createEl('li', { text: files(p.same) + ' schon gleich' })
    if (p.different) ul.createEl('li', { text: files(p.different) + ' an beiden Orten vorhanden, aber verschieden' })
    list(el, `${files(p.deleteHere.length)} hier löschen, sie kommen in den Ordner .trash:`, p.deleteHere)
    list(el, `${files(p.deleteThere.length)} im Wiki löschen, dort lässt es sich zurücknehmen:`, p.deleteThere)
    list(el, `${files(p.refused.length)} nicht abgleichen:`, p.refused.map((r) => `${r.path}: ${r.why}`))
    const choose = p.first && p.different > 0
    if (choose) el.createEl('p', { text: 'Welcher Stand soll bei den verschiedenen Dateien gelten? Verloren geht keiner: Deine Fassung käme in den Ordner _Konflikte, die des Wikis bliebe in dessen Verlauf.' })
    const buttons = el.createDiv({ cls: 'neues-wiki-knoepfe' })
    buttons.createEl('button', { text: 'Abbrechen' }).onclick = () => modal.close()
    if (choose) {
      button('Stand von hier gilt', 'obsidian', false)
      button('Stand im Wiki gilt', 'wiki', true)
    } else button(p.first ? 'Abgleichen' : 'Trotzdem abgleichen', 'wiki', true)
    modal.open()
  })

class Tab extends PluginSettingTab {
  private plugin: WikiSync
  constructor(app: App, plugin: WikiSync) {
    super(app, plugin)
    this.plugin = plugin
  }

  display() {
    const { containerEl: el, plugin } = this
    const s = plugin.settings
    el.empty()
    new Setting(el)
      .setName('Adresse des Wikis')
      .setDesc(s.address.startsWith('http:') && !/^http:\/\/(localhost|127\.)/.test(s.address) ? 'Achtung: Ohne https kann im Netz jeder mitlesen, auch den Schlüssel.' : 'Zum Beispiel https://wiki.example.org')
      .addText((t) => {
        t.setValue(s.address)
        t.inputEl.onblur = () => {
          const address = cleanAddress(t.getValue())
          if (t.getValue().trim() && !address) new Notice('Die Adresse muss mit https:// oder http:// beginnen.')
          else if (address !== plugin.settings.address) void plugin.change({ address }).then(() => this.display())
        }
      })
    new Setting(el)
      .setName('Schlüssel')
      .setDesc('Gibt es im Wiki im persönlichen Bereich unter „Obsidian“. Er bleibt auf diesem Gerät.')
      .addText((t) => {
        t.inputEl.type = 'password'
        t.setValue(plugin.secret()).onChange((v) => plugin.app.saveLocalStorage(secretKey, v.trim() || null))
      })
    new Setting(el)
      .setName('Ordner im Tresor')
      .setDesc('Nur dieser Ordner wird abgeglichen. Leer gelassen ist es der ganze Tresor.')
      .addText((t) => {
        t.setPlaceholder('ganzer Tresor').setValue(s.folder)
        t.inputEl.onblur = () => {
          const folder = t.getValue().trim() ? normalizePath(t.getValue().trim()) : ''
          if (folder !== plugin.settings.folder) void plugin.change({ folder: folder === '/' ? '' : folder })
        }
      })
    new Setting(el)
      .setName('Ordner auslassen')
      .setDesc('Einer je Zeile. Der Ordner _Konflikte bleibt immer hier.')
      .addTextArea((t) => t.setValue(s.skip).onChange((skip) => plugin.change({ skip })))
    new Setting(el)
      .setName('Von selbst abgleichen')
      .setDesc('Alle so viele Minuten, 0 schaltet es ab. Beginnt nach dem ersten Abgleich, den du selbst startest.')
      .addText((t) => {
        t.inputEl.type = 'number'
        t.setValue(String(s.minutes)).onChange((v) => plugin.change({ minutes: Math.max(0, Math.min(1440, Math.round(Number(v) || 0))) }))
      })
    new Setting(el)
      .setName('Eingefügte Bilder zur Notiz räumen')
      .setDesc('Verschiebt Dateien, die eine Notiz benutzt, in deren Ordner „Name.dateien“. Nur dort findet sie das Wiki.')
      .addToggle((t) => t.setValue(s.gather).onChange((gather) => plugin.change({ gather })))
    new Setting(el).setName('Jetzt abgleichen').addButton((b) =>
      b
        .setButtonText('Abgleichen')
        .setCta()
        .onClick(() => void plugin.run(false)),
    )
    new Setting(el)
      .setName('Neu beginnen')
      .setDesc('Vergisst den gemerkten Stand. Dateien bleiben unverändert, der nächste Abgleich ist wieder ein erster.')
      .addButton((b) => b.setButtonText('Vergessen').onClick(() => void plugin.reset().then(() => new Notice('Der nächste Abgleich beginnt neu.'))))
  }
}
