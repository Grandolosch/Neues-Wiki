import { remember } from './cookie'

/**
 * Das Verzeichnis funktioniert als gewöhnliches Formular. Mit JavaScript wirkt
 * jede Auswahl sofort: Der Server baut die Seite neu, und hier werden nur die
 * Teile ausgetauscht, die sich geändert haben.
 */
export function enhanceDirectory(form: HTMLFormElement) {
  let running: AbortController | null = null
  let timer = 0

  const address = () => {
    const q = new URLSearchParams()
    for (const [name, value] of new FormData(form)) if (typeof value === 'string' && value) q.append(name, value)
    return q
  }

  async function refresh() {
    running?.abort()
    const mine = (running = new AbortController())
    const result = document.getElementById('v-ergebnis')
    result?.setAttribute('aria-busy', 'true')
    try {
      const q = address()
      const r = await fetch(form.action + '?' + q, { signal: mine.signal })
      if (!r.ok) throw new Error(String(r.status))
      const page = new DOMParser().parseFromString(await r.text(), 'text/html')
      if (mine.signal.aborted) return
      if (!page.getElementById('v-ergebnis')) throw new Error('unerwartete Antwort')
      swap(page)
      for (const name of [...q.keys()]) if (name.startsWith('s.') || name === 'reiter') q.delete(name)
      history.replaceState(history.state, '', '?' + q)
    } catch {
      if (!mine.signal.aborted) form.submit() // dann eben mit neuer Seite
    }
  }

  function swap(page: Document) {
    const focused = document.activeElement
    const back = focused instanceof HTMLInputElement && focused.closest('.werte') ? ([focused.name, focused.value] as const) : null
    const open = [...document.querySelectorAll<HTMLElement>('details.region[open]')].map((d) => d.dataset.region)
    const scroll = [...document.querySelectorAll('.werte')].map((w) => [w.id, w.scrollTop] as const)
    for (const selector of ['#v-ergebnis', '#v-anzahl', '#v-buchstaben nav', '#v-zurueck', '#v-filterknopf', '.werte', '.leeren', '.filter b']) {
      for (const part of page.querySelectorAll(selector)) {
        const old = part.id ? document.getElementById(part.id) : document.querySelector(selector)
        old?.replaceWith(document.adoptNode(part))
      }
    }
    for (const [id, top] of scroll) document.getElementById(id)!.scrollTop = top
    for (const d of document.querySelectorAll<HTMLDetailsElement>('details.region')) d.open ||= open.includes(d.dataset.region)
    if (back) {
      const [name, value] = back
      ;[...form.querySelectorAll<HTMLInputElement>('.werte input')].find((i) => i.name === name && i.value === value)?.focus()
    }
  }

  form.classList.add('sofort')
  form.addEventListener('submit', (e) => {
    e.preventDefault()
    void refresh()
  })
  form.addEventListener('change', (e) => {
    const input = e.target as HTMLInputElement
    if (input.type === 'search' || input.name === 'reiter') return
    if (input.name === 'verknuepfung') remember('verknuepfung', input.value === 'oder' ? 'oder' : null)
    void refresh()
  })
  form.addEventListener('input', (e) => {
    if ((e.target as HTMLInputElement).type !== 'search') return
    clearTimeout(timer)
    timer = window.setTimeout(() => void refresh(), 120)
  })
  // Rechtsklick auf einen Buchstaben filtert nach ihm.
  form.addEventListener('contextmenu', (e) => {
    const letter = (e.target as Element).closest<HTMLElement>('[data-buchstabe]')?.dataset.buchstabe
    const box = [...form.querySelectorAll<HTMLInputElement>('input[name="b"]')].find((i) => i.value === letter)
    if (!box) return
    e.preventDefault()
    box.checked = !box.checked
    void refresh()
  })
  form.addEventListener('click', (e) => {
    const target = e.target as Element
    if (target.matches('.umschalter i')) target.closest('.umschalter')!.querySelector<HTMLInputElement>('input:not(:checked)')?.click()
    const reset = target.closest('.leeren a')
    if (!reset) return
    e.preventDefault()
    for (const box of reset.closest('.feldkasten')!.querySelectorAll<HTMLInputElement>('.werte input')) box.checked = false
    void refresh()
  })

  document.addEventListener('click', (e) => {
    const target = e.target as Element
    if (e.altKey) {
      const list = target.closest<HTMLElement>('a[data-verweise]')?.dataset.verweise
      if (list) {
        e.preventDefault()
        location.assign(list)
      }
    }
  })
  // Den ganzen Filterbereich schließt Escape.
  form.addEventListener('keydown', (e) => {
    const box = document.getElementById('v-auf') as HTMLInputElement | null
    if (e.key !== 'Escape' || !box?.checked) return
    e.preventDefault()
    box.checked = false
    box.focus()
  })
}
