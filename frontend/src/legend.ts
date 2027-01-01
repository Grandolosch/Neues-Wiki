/** Legende: Beim Aufklappen laden die Seiten und für Admins die Formulare eines Werts nach. */
export function enhanceLegend(box: HTMLElement) {
  box.addEventListener(
    'toggle',
    (e) => {
      const details = e.target as HTMLDetailsElement
      if (!details.open) return
      if (details.dataset.laden) void fill(details)
      for (const part of details.querySelectorAll<HTMLElement>(':scope > .einzelheiten > [data-laden]')) void fill(part)
    },
    true,
  )
  box.addEventListener('click', (e) => {
    const more = (e.target as Element).closest<HTMLAnchorElement>('.personen a[href^="/-/legende/seiten"]')
    if (!more || e.ctrlKey || e.metaKey || e.shiftKey) return
    e.preventDefault()
    void load(more.href).then((list) => more.closest('li')!.replaceWith(...list.children), () => location.assign(more.href))
  })
  const jump = () => {
    const at = document.getElementById(decodeURIComponent(location.hash.slice(1)))
    if (!at) return
    for (let d: Element | null = at; d; d = d.parentElement) if (d instanceof HTMLDetailsElement) d.open = true
    at.scrollIntoView({ block: 'center' })
  }
  addEventListener('hashchange', jump)
  jump()
}

async function load(url: string): Promise<Element> {
  const r = await fetch(url)
  if (!r.ok) throw new Error(String(r.status))
  const part = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('[data-teil]')
  if (!part) throw new Error('unerwartete Antwort')
  return document.adoptNode(part)
}

/** Ersetzt den Link, der ohne JavaScript zur eigenen Seite führt. */
async function fill(part: HTMLElement) {
  const url = part.dataset.laden
  if (!url) return
  delete part.dataset.laden
  try {
    const found = await load(url)
    const link = part.querySelector(':scope > p')
    if (link) link.replaceWith(found)
  } catch {
    part.dataset.laden = url // der Link bleibt stehen
  }
}
