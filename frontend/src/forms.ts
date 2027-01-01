import { iconMarkup } from './icons'

/** Passwortfelder bekommen eine Schaltfläche zum Anzeigen und Verbergen. */
export function addPasswordToggles() {
  for (const input of document.querySelectorAll<HTMLInputElement>('input[type="password"]')) {
    const box = document.createElement('span')
    box.className = 'passwortfeld'
    const button = document.createElement('button')
    button.type = 'button'
    const show = (visible: boolean) => {
      input.type = visible ? 'text' : 'password'
      button.innerHTML = iconMarkup(visible ? 'eye-slash' : 'far-eye')
      button.title = visible ? 'Passwort verbergen' : 'Passwort anzeigen'
      button.setAttribute('aria-label', visible ? 'Passwort verbergen' : 'Passwort anzeigen')
    }
    button.addEventListener('click', () => show(input.type === 'password'))
    // Der Browser soll das Feld beim Absenden als Passwort erkennen.
    input.form?.addEventListener('submit', () => show(false))
    input.replaceWith(box)
    box.append(input, button)
    show(false)
  }
}

/** Beim Verlassen ungespeicherter Einstellungen: speichern, verwerfen oder bleiben. */
export function guardForms() {
  const changed = new Set<HTMLFormElement>()
  for (const form of document.querySelectorAll<HTMLFormElement>('form[data-warnen]')) {
    form.addEventListener('input', () => changed.add(form))
    form.addEventListener('submit', () => changed.delete(form))
  }
  addEventListener('beforeunload', (e) => {
    if (changed.size) e.preventDefault()
  })
  document.addEventListener('click', (e) => {
    const link = (e.target as Element).closest?.('a[href]') as HTMLAnchorElement | null
    if (!changed.size || !link || e.defaultPrevented || e.button || e.ctrlKey || e.metaKey || e.shiftKey || link.target || link.download) return
    if (link.origin === location.origin && link.pathname === location.pathname && link.search === location.search) return
    e.preventDefault()
    void ask(changed, link.href)
  })
}

async function ask(changed: Set<HTMLFormElement>, target: string) {
  const leave = () => {
    changed.clear()
    location.href = target
  }
  const answer = await choose()
  if (answer === 'verwerfen') return leave()
  if (answer !== 'speichern') return
  for (const form of changed) {
    if (!form.reportValidity()) return
    const data = new FormData(form)
    const button = form.querySelector<HTMLButtonElement>('button:not([type="button"])[name]')
    if (button) data.append(button.name, button.value)
    const body = form.enctype === 'multipart/form-data' ? data : new URLSearchParams(data as unknown as Record<string, string>)
    const answer = await fetch(form.action, { method: 'POST', body }).catch(() => null)
    if (!answer?.ok) {
      // Auf dem gewöhnlichen Weg zeigt das Wiki, was nicht stimmt.
      changed.delete(form)
      form.requestSubmit(button)
      return
    }
    changed.delete(form)
  }
  leave()
}

function choose(): Promise<string> {
  const dialog = document.createElement('dialog')
  dialog.className = 'frage'
  dialog.setAttribute('aria-labelledby', 'w-frage')
  dialog.innerHTML = `<form method="dialog"><h2 id="w-frage">Änderungen speichern?</h2>
<p>Du hast Einstellungen geändert, aber noch nicht gespeichert.</p>
<p class="knoepfe"><button class="knopf" value="speichern">Speichern</button><button class="knopf zweit" value="verwerfen">Verwerfen</button><button class="knopf zweit" value="bleiben">Bleiben</button></p></form>`
  document.body.append(dialog)
  dialog.showModal()
  return new Promise((done) =>
    dialog.addEventListener('close', () => {
      dialog.remove()
      done(dialog.returnValue)
    }),
  )
}

/** Auswahlfelder, die ihr Formular sofort abschicken. */
export function submitAtOnce() {
  for (const select of document.querySelectorAll<HTMLSelectElement>('select[data-sofort]')) {
    select.form?.querySelector('button')?.setAttribute('hidden', '')
    select.addEventListener('change', () => select.form?.submit())
  }
}

/** Kleine Helfer: zurück zur vorigen Seite und der Ordner beim Umbenennen. */
/** Fragt vor dem endgültigen Löschen nach. */
export function enableQuestions() {
  document.addEventListener('submit', (e) => {
    const form = e.target as HTMLFormElement
    const question = form.dataset.sicher
    if (!question) return
    if (!confirm(question)) return e.preventDefault()
    const yes = document.createElement('input')
    Object.assign(yes, { type: 'hidden', name: 'sicher', value: 'ja' })
    form.append(yes)
  })
  for (const all of document.querySelectorAll<HTMLInputElement>('[data-alle]')) {
    const boxes = () => all.closest('form')!.querySelectorAll<HTMLInputElement>(`input[name="${all.dataset.alle}"]`)
    all.addEventListener('change', () => boxes().forEach((b) => (b.checked = all.checked)))
  }
}

export function enableSmallHelpers() {
  const back = document.querySelector<HTMLElement>('[data-zurueck]')
  if (back && history.length > 1) {
    back.hidden = false
    back.addEventListener('click', (e) => {
      e.preventDefault()
      history.back()
    })
  }
  const folders = document.getElementById('w-ordnerwahl')
  const name = folders?.closest('form')?.querySelector<HTMLInputElement>('input[name="name"]')
  if (!folders || !name || !folders.querySelector('button')) return
  folders.hidden = false
  const all = [...folders.querySelectorAll('button')].map((b) => b.dataset.ordner ?? '')
  folders.addEventListener('click', (e) => {
    const folder = (e.target as Element).closest('button')?.dataset.ordner
    if (folder === undefined) return
    const now = all.find((f) => name.value.startsWith(f)) ?? ''
    name.value = (folder === now ? '' : folder) + name.value.slice(now.length)
    name.focus()
  })
}
