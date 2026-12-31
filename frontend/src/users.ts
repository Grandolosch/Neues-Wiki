/** Benutzerliste: Häkchen, Gruppe und Ziehen mit der Maus speichern sofort. */

interface Saved {
  approved: boolean
  admin: boolean
  group: number
}

const say = (text: string, bad = false) => {
  const box = document.getElementById('w-benutzer-meldung')
  if (!box) return
  box.textContent = text
  box.classList.toggle('fehlt', bad)
}

async function store(row: HTMLElement, change: { field: string; on?: boolean; group?: number }): Promise<Saved | null> {
  try {
    const response = await fetch(`/-/api/benutzer/${row.dataset.konto}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(change),
    })
    const data = (await response.json().catch(() => null)) as (Saved & { error?: string }) | null
    if (response.ok && data) {
      say('Gespeichert: ' + (row.querySelector('a')?.textContent ?? ''))
      return data
    }
    say(data?.error ?? `Das Wiki meldet einen Fehler (${response.status}).`, true)
  } catch {
    say('Das Wiki ist nicht erreichbar. Nichts wurde geändert.', true)
  }
  return null
}

export function mountUsers(list: HTMLElement) {
  const box = (row: HTMLElement, name: string) => row.querySelector<HTMLInputElement>(`input[name="${name}"]`)
  const groupField = (row: HTMLElement) => row.querySelector<HTMLSelectElement>('select[name="gruppe"]')

  async function move(row: HTMLElement, group: number) {
    const from = row.closest<HTMLElement>('[data-gruppe]')
    const saved = await store(row, { field: 'gruppe', group })
    const now = saved ? String(saved.group) : (from?.dataset.gruppe ?? '0')
    const field = groupField(row)
    if (field) field.value = now
    if (!saved) return
    const target = list.querySelector(`[data-gruppe="${now}"] tbody`)
    if (!target) return location.reload() // „Ohne Gruppe“ war leer und fehlt deshalb
    const focused = row.contains(document.activeElement) ? (document.activeElement as HTMLElement) : null
    target.append(row)
    focused?.focus()
  }

  list.addEventListener('change', (e) => {
    const field = e.target as HTMLInputElement | HTMLSelectElement
    const row = field.closest<HTMLElement>('[data-konto]')
    if (!row) return
    if (field instanceof HTMLSelectElement) return void move(row, Number(field.value))
    const on = field.checked
    void store(row, { field: field.name, on }).then((saved) => {
      if (!saved) {
        field.checked = !on
        return
      }
      const approved = box(row, 'freigegeben')
      const admin = box(row, 'admin')
      if (approved) approved.checked = saved.approved
      if (admin) admin.checked = saved.admin
    })
  })

  let dragged: HTMLElement | null = null
  const section = (e: Event) => (e.target as HTMLElement).closest<HTMLElement>('[data-gruppe]')
  const mark = (s: HTMLElement | null) => {
    for (const el of list.querySelectorAll('.ziel')) el.classList.remove('ziel')
    s?.classList.add('ziel')
  }
  list.addEventListener('dragstart', (e) => {
    dragged = (e.target as HTMLElement).closest<HTMLElement>('[data-konto]')
    if (dragged) e.dataTransfer?.setData('text/plain', dragged.querySelector('a')?.textContent ?? '')
  })
  list.addEventListener('dragover', (e) => {
    if (!dragged || !section(e)) return
    e.preventDefault()
    mark(section(e))
  })
  list.addEventListener('dragend', () => {
    dragged = null
    mark(null)
  })
  list.addEventListener('drop', (e) => {
    const target = section(e)
    if (!dragged || !target) return
    e.preventDefault()
    if (target !== dragged.closest('[data-gruppe]')) void move(dragged, Number(target.dataset.gruppe))
    dragged = null
    mark(null)
  })
}
