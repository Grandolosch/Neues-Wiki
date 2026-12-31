import { compare, kindOf } from './sorting'

const fold = (s: string) => s.toLocaleLowerCase('de')

/** Macht eine fertige Tabelle durchsuchbar, sortierbar und blätterbar. */
export function enhanceTable(box: HTMLElement) {
  const table = box.querySelector('table')
  const body = table?.tBodies[0]
  if (!table || !body || box.dataset.bereit) return
  box.dataset.bereit = 'ja'
  const all = [...body.rows].map((row) => ({ row, cells: [...row.cells].map((c) => c.textContent ?? ''), text: fold(row.textContent ?? '') }))
  const size = Number(box.dataset.zeilen) || 0
  let rows = all
  let query = ''
  let page = 0
  let sorted: { column: number; down: boolean } | null = null

  const status = document.createElement('p')
  status.className = 'hilfe'
  status.setAttribute('role', 'status')
  const back = pager('Zurück', -1)
  const next = pager('Weiter', 1)
  const foot = document.createElement('div')
  foot.className = 'tabellenfuss'
  foot.append(back, status, next)
  box.append(foot)

  function pager(label: string, step: number) {
    const b = document.createElement('button')
    b.type = 'button'
    b.className = 'klein-knopf'
    b.textContent = label
    b.addEventListener('click', () => {
      page += step
      show()
    })
    return b
  }

  function show() {
    const words = fold(query).split(/\s+/).filter(Boolean)
    const hits = rows.filter((r) => words.every((w) => r.text.includes(w)))
    const per = size || Math.max(hits.length, 1)
    const last = Math.max(0, Math.ceil(hits.length / per) - 1)
    page = Math.min(Math.max(page, 0), last)
    body!.replaceChildren(...hits.slice(page * per, (page + 1) * per).map((r) => r.row))
    const from = hits.length ? page * per + 1 : 0
    status.textContent =
      hits.length === 0
        ? 'Keine Treffer'
        : last > 0
          ? `${from} bis ${Math.min(hits.length, (page + 1) * per)} von ${hits.length}`
          : hits.length < all.length
            ? `${hits.length} von ${all.length}`
            : ''
    back.hidden = next.hidden = last === 0
    back.disabled = page === 0
    next.disabled = page === last
  }

  if ('suche' in box.dataset) {
    const input = document.createElement('input')
    input.type = 'search'
    input.placeholder = 'Tabelle durchsuchen'
    input.setAttribute('aria-label', 'Tabelle durchsuchen')
    input.addEventListener('input', () => {
      query = input.value
      page = 0
      show()
    })
    box.querySelector('.tabellenrahmen')?.before(input)
  }

  if ('sortieren' in box.dataset) {
    const heads = [...(table.tHead?.rows[0]?.cells ?? [])]
    heads.forEach((th, column) => {
      const button = document.createElement('button')
      button.type = 'button'
      button.append(...th.childNodes)
      th.append(button)
      button.addEventListener('click', (e) => {
        if ((e.target as Element).closest('a')) return
        // aufsteigend, absteigend, ursprüngliche Reihenfolge
        sorted = sorted?.column !== column ? { column, down: false } : sorted.down ? null : { column, down: true }
        for (const h of heads) h.removeAttribute('aria-sort')
        if (sorted) {
          const { down } = sorted
          th.setAttribute('aria-sort', down ? 'descending' : 'ascending')
          const kind = kindOf(all.map((r) => r.cells[column] ?? ''))
          rows = [...all].sort((a, b) => compare(a.cells[column] ?? '', b.cells[column] ?? '', kind, down))
        } else {
          rows = all
        }
        page = 0
        show()
      })
    })
  }
  // Ein Sprung zu einer Fundstelle führt auf das richtige Blatt.
  const target = location.hash.startsWith('#verweis-') ? document.getElementById(location.hash.slice(1)) : null
  const found = all.findIndex((r) => r.row.contains(target))
  if (size && target && found >= 0) page = Math.floor(found / size)
  show()
  if (found >= 0) target?.scrollIntoView({ block: 'center' })
}
