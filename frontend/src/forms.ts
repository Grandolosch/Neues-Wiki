/** Passwortfelder bekommen eine Schaltfläche zum Anzeigen und Verbergen. */
export function addPasswordToggles() {
  for (const input of document.querySelectorAll<HTMLInputElement>('input[type="password"]')) {
    const box = document.createElement('span')
    box.className = 'passwortfeld'
    const button = document.createElement('button')
    button.type = 'button'
    const show = (visible: boolean) => {
      input.type = visible ? 'text' : 'password'
      button.textContent = visible ? 'Verbergen' : 'Anzeigen'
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

/** Warnt beim Verlassen, wenn Einstellungen noch nicht gespeichert sind. */
export function guardForms() {
  for (const form of document.querySelectorAll<HTMLFormElement>('form[data-warnen]')) {
    let changed = false
    form.addEventListener('input', () => (changed = true))
    form.addEventListener('submit', () => (changed = false))
    addEventListener('beforeunload', (e) => {
      if (changed) e.preventDefault()
    })
  }
}
