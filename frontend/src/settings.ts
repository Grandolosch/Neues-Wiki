import { suggestPage } from './search'

/** Menüeditor der Seitenleiste: Zeilen hinzufügen, entfernen und umordnen. */
export function enhanceMenuEditor(list: HTMLElement) {
  const template = document.querySelector<HTMLTemplateElement>('#w-menuezeile')
  const buttons = document.getElementById('w-menueknoepfe')
  if (!template || !buttons) return
  buttons.hidden = false
  const changed = () => list.dispatchEvent(new Event('input', { bubbles: true }))

  const input = buttons.querySelector('input')!
  const put = (row: HTMLElement, before: Node | null = null) => {
    list.insertBefore(row, before)
    const page = row.querySelector<HTMLInputElement>('input[data-seite]')
    if (page) suggestPage(page)
    changed()
  }
  const add = (target: string) => {
    const row = template.content.firstElementChild!.cloneNode(true) as HTMLElement
    row.querySelector<HTMLInputElement>('input[name="ziel"]')!.value = target
    put(row)
    return row
  }
  const take = () => {
    const row = add(input.value.trim())
    if (!input.value) row.querySelector<HTMLInputElement>('input[name="ziel"]')!.focus()
    input.value = ''
  }
  buttons.querySelector('button')!.addEventListener('click', take)
  input.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' || e.defaultPrevented) return
    e.preventDefault()
    take()
  })
  if (!list.children.length) add('')

  list.addEventListener('click', (e) => {
    const button = (e.target as Element).closest<HTMLElement>('[data-tun]')
    const row = button?.closest('li')
    if (!button || !row) return
    if (button.dataset.tun === 'doppelt') {
      const copy = template.content.firstElementChild!.cloneNode(true) as HTMLElement
      const from = row.querySelectorAll<HTMLInputElement | HTMLSelectElement>('[name]')
      copy.querySelectorAll<HTMLInputElement | HTMLSelectElement>('[name]').forEach((field, i) => (field.value = from[i]!.value))
      put(copy, row.nextSibling)
      return
    }
    const neighbour = (row.nextElementSibling ?? row.previousElementSibling)?.querySelector<HTMLElement>('[data-tun="weg"]')
    row.remove()
    ;(neighbour ?? input).focus()
    changed()
  })

  // Am Griff verschieben auch die Pfeiltasten.
  list.addEventListener('keydown', (e) => {
    const grip = (e.target as Element).closest<HTMLElement>('.griff')
    const row = grip?.closest('li')
    if (!grip || !row || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return
    e.preventDefault()
    if (e.key === 'ArrowUp') row.previousElementSibling?.before(row)
    else row.nextElementSibling?.after(row)
    grip.focus()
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
