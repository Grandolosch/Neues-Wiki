import { suggestPage } from './search'

/** Menüeditor der Seitenleiste: Zeilen hinzufügen, entfernen und umordnen. */
export function enhanceMenuEditor(list: HTMLElement) {
  const template = document.querySelector<HTMLTemplateElement>('#w-menuezeile')
  const buttons = document.getElementById('w-menueknoepfe')
  if (!template || !buttons) return
  buttons.hidden = false
  const changed = () => list.dispatchEvent(new Event('input', { bubbles: true }))

  const add = (line: boolean) => {
    const row = template.content.firstElementChild!.cloneNode(true) as HTMLElement
    if (line) {
      row.classList.add('linie')
      row.querySelector<HTMLInputElement>('input[name="linie"]')!.value = 'ja'
    }
    list.append(row)
    const page = row.querySelector<HTMLInputElement>('input[data-seite]')
    if (page) suggestPage(page)
    if (!line) row.querySelector<HTMLInputElement>('input[name="titel"]')?.focus()
    changed()
  }
  buttons.addEventListener('click', (e) => {
    const kind = (e.target as HTMLElement).dataset.neu
    if (kind) add(kind === 'linie')
  })

  list.addEventListener('click', (e) => {
    const button = (e.target as HTMLElement).closest<HTMLElement>('[data-tun]')
    const row = button?.closest('li')
    if (!button || !row) return
    const next = row.nextElementSibling
    if (button.dataset.tun === 'weg') {
      const neighbour = (next ?? row.previousElementSibling)?.querySelector<HTMLElement>('[data-tun="weg"]')
      row.remove()
      ;(neighbour ?? buttons.querySelector('button'))?.focus()
    } else if (button.dataset.tun === 'hoch') {
      row.previousElementSibling?.before(row)
      button.focus()
    } else {
      next?.after(row)
      button.focus()
    }
    changed()
  })

  // Ziehen am Griff, mit Maus und Finger
  let dragged: HTMLElement | null = null
  list.addEventListener('pointerdown', (e) => {
    const grip = (e.target as HTMLElement).closest<HTMLElement>('.griff')
    if (!grip) return
    e.preventDefault()
    dragged = grip.closest('li')
    dragged?.classList.add('gezogen')
    list.setPointerCapture(e.pointerId)
  })
  list.addEventListener('pointermove', (e) => {
    if (!dragged) return
    for (const row of list.children) {
      if (row === dragged) continue
      const box = row.getBoundingClientRect()
      const middle = box.top + box.height / 2
      const below = !!(dragged.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING)
      if (below && e.clientY > middle) row.after(dragged)
      else if (!below && e.clientY < middle) {
        row.before(dragged)
        break
      }
    }
  })
  const drop = () => {
    if (!dragged) return
    dragged.classList.remove('gezogen')
    dragged = null
    changed()
  }
  list.addEventListener('pointerup', drop)
  list.addEventListener('pointercancel', drop)
}
