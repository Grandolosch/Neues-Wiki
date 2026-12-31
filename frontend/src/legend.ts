/** Legende: Seiten je Wert aufklappen und in den Werten suchen. */
export function enhanceLegend() {
  for (const link of document.querySelectorAll<HTMLAnchorElement>('a[data-aufklappen]')) {
    link.setAttribute('role', 'button')
    link.setAttribute('aria-expanded', 'false')
  }
  document.addEventListener('click', (e) => {
    const link = (e.target as Element).closest<HTMLAnchorElement>('a[data-aufklappen]')
    if (!link || e.ctrlKey || e.metaKey || e.shiftKey) return
    e.preventDefault()
    void toggle(link)
  })

  const search = document.getElementById('l-suche')
  const input = search?.querySelector('input')
  if (!search || !input) return
  const rows = [...document.querySelectorAll<HTMLElement>('.legendenliste > li')]
  search.hidden = rows.length < 12
  input.addEventListener('input', () => {
    const q = input.value.trim().toLowerCase()
    for (const row of rows) row.classList.toggle('nicht-da', !(row.querySelector('span')?.textContent ?? '').toLowerCase().includes(q))
    for (const part of document.querySelectorAll('.legendenteil')) part.classList.toggle('nicht-da', q !== '' && !part.querySelector('.legendenliste > li:not(.nicht-da)'))
  })
}

async function toggle(link: HTMLAnchorElement) {
  const row = link.closest('li')!
  const open = link.getAttribute('aria-expanded') === 'true'
  link.setAttribute('aria-expanded', String(!open))
  const list = row.querySelector('ul')
  if (list) {
    list.hidden = open
    return
  }
  try {
    const r = await fetch(link.href)
    if (!r.ok) throw new Error(String(r.status))
    const page = new DOMParser().parseFromString(await r.text(), 'text/html')
    const found = page.getElementById('l-seiten')
    if (!found) throw new Error('unerwartete Antwort')
    found.removeAttribute('id')
    found.className = ''
    for (const more of found.querySelectorAll<HTMLAnchorElement>('a[href^="?"]')) more.href = '/-/legende/seiten' + more.getAttribute('href')
    row.append(document.adoptNode(found))
  } catch {
    location.assign(link.href)
  }
}
