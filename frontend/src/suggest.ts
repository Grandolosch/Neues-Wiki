import { icon } from './icons'

export interface Source<T> {
  load: (query: string, signal: AbortSignal) => Promise<T[]>
  /** Text der Zeile und ein kleiner Zusatz dahinter. */
  label: (item: T) => readonly [string, string?]
  choose: (item: T, newTab: boolean) => void
  /** Ab so vielen Zeichen erscheinen Vorschläge. */
  min: number
}

let count = 0

/**
 * Hängt eine Vorschlagsliste an ein Eingabefeld. Bedient wird sie mit den
 * Pfeiltasten, Eingabe und Escape. Ohne Auswahl behält Eingabe ihre übliche
 * Wirkung.
 */
export function offerSuggestions<T>(input: HTMLInputElement, source: Source<T>): () => void {
  const id = `w-vorschlaege-${++count}`
  const list = document.createElement('ul')
  list.id = id
  list.className = 'vorschlaege'
  list.setAttribute('role', 'listbox')
  list.setAttribute('aria-label', 'Vorschläge')
  list.hidden = true
  input.after(list)
  for (const [name, value] of [['role', 'combobox'], ['aria-autocomplete', 'list'], ['aria-controls', id], ['aria-expanded', 'false']] as const) input.setAttribute(name, value)

  let items: T[] = []
  let at = -1
  let shown = '' // Eingabe, zu der die Liste gehört
  let running: AbortController | null = null
  let again = false

  const close = () => {
    running?.abort()
    list.hidden = true
    items = []
    mark(-1)
    input.setAttribute('aria-expanded', 'false')
  }
  const mark = (next: number) => {
    list.children[at]?.setAttribute('aria-selected', 'false')
    at = next
    const row = list.children[at]
    row?.setAttribute('aria-selected', 'true')
    row?.scrollIntoView({ block: 'nearest' })
    if (row) input.setAttribute('aria-activedescendant', row.id)
    else input.removeAttribute('aria-activedescendant')
  }
  const pick = (i: number, newTab: boolean) => {
    const item = items[i]
    if (item === undefined) return
    close()
    source.choose(item, newTab)
  }
  const show = () => {
    list.replaceChildren(
      ...items.map((item, i) => {
        const [text, note] = source.label(item)
        const row = document.createElement('li')
        row.id = `${id}-${i}`
        row.setAttribute('role', 'option')
        row.setAttribute('aria-selected', 'false')
        row.append(icon('far-file-alt'), text)
        if (note) {
          const small = document.createElement('small')
          small.textContent = note
          row.append(' ', small)
        }
        row.addEventListener('mousedown', (e) => e.preventDefault()) // das Feld behält den Fokus
        row.addEventListener('mouseenter', () => mark(i))
        row.addEventListener('click', (e) => pick(i, e.ctrlKey || e.metaKey || e.shiftKey))
        return row
      }),
    )
    at = -1
    mark(-1)
    list.hidden = items.length === 0
    input.setAttribute('aria-expanded', String(items.length > 0))
  }
  // Es ist höchstens eine Anfrage unterwegs. So erscheinen Vorschläge sofort,
  // ohne dass schnelles Tippen den Server beschäftigt.
  const update = async () => {
    const query = input.value.trim()
    if ([...query].length < source.min) return close()
    if (running && !running.signal.aborted) {
      again = true
      return
    }
    const mine = (running = new AbortController())
    const found = await source.load(query, mine.signal).catch(() => [] as T[])
    if (mine.signal.aborted) return
    running = null
    if (document.activeElement === input) {
      items = found
      shown = query
      show()
    }
    if (again) {
      again = false
      if (input.value.trim() !== shown) void update()
    }
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.isComposing) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      if (list.hidden) return void update()
      e.preventDefault()
      const step = e.key === 'ArrowDown' ? 1 : -1
      // Vor dem ersten und nach dem letzten Vorschlag steht das Feld selbst.
      const n = items.length + 1
      mark(((at + 1 + step + n) % n) - 1)
    } else if (e.key === 'Enter' && at >= 0) {
      e.preventDefault()
      e.stopImmediatePropagation()
      pick(at, e.ctrlKey || e.metaKey)
    } else if (e.key === 'Escape' && !list.hidden) {
      e.preventDefault()
      e.stopPropagation()
      close()
    }
  }
  const onInput = () => void update()
  input.addEventListener('input', onInput)
  input.addEventListener('keydown', onKey)
  input.addEventListener('blur', close)
  if (source.min === 0) input.addEventListener('focus', onInput)
  return () => {
    close()
    list.remove()
    input.removeEventListener('input', onInput)
    input.removeEventListener('keydown', onKey)
    input.removeEventListener('blur', close)
    input.removeEventListener('focus', onInput)
  }
}

export async function loadJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const r = await fetch(url, signal ? { signal } : {})
  if (!r.ok) throw new Error(`Fehler ${r.status}`)
  return (await r.json()) as T
}
