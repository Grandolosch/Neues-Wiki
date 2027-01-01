/** Schaltflächen, die einen fertigen Verweis in die Zwischenablage legen. */
export function enableCopying() {
  for (const b of document.querySelectorAll<HTMLButtonElement>('button[data-kopieren]')) {
    const label = b.textContent
    b.hidden = false
    b.addEventListener('click', () => {
      void copy(b.dataset.kopieren ?? '').then((ok) => {
        b.textContent = ok ? 'Kopiert' : 'Kopieren ist hier nicht möglich'
        setTimeout(() => (b.textContent = label), 1500)
      })
    })
  }
}

export async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    // Ohne HTTPS gibt es die Zwischenablage nur auf dem alten Weg.
    const area = document.createElement('textarea')
    area.value = text
    document.body.append(area)
    area.select()
    const ok = document.execCommand('copy')
    area.remove()
    return ok
  }
}

/** Hochladen mit Fortschritt und Ablegen per Maus. Ohne JavaScript geht es als gewöhnliches Formular. */
export function enableUploads() {
  for (const form of document.querySelectorAll<HTMLFormElement>('form[data-hochladen]')) {
    const input = form.querySelector<HTMLInputElement>('input[type="file"]')
    const status = form.querySelector<HTMLElement>('[role="status"]')
    const button = form.querySelector('button')
    if (!input || !status || !button) continue
    const mark = (on: boolean) => form.classList.toggle('ziel', on)
    form.addEventListener('dragover', (e) => {
      if (!e.dataTransfer?.types.includes('Files')) return
      e.preventDefault()
      mark(true)
    })
    form.addEventListener('dragleave', (e) => {
      if (!form.contains(e.relatedTarget as Node | null)) mark(false)
    })
    form.addEventListener('drop', (e) => {
      mark(false)
      if (!e.dataTransfer?.files.length) return
      e.preventDefault()
      input.files = e.dataTransfer.files
      if (input.multiple) form.requestSubmit()
    })
    form.addEventListener('submit', (e) => {
      e.preventDefault()
      button.disabled = true
      const fail = (text: string) => {
        button.disabled = false
        status.textContent = text
        status.classList.add('meldung', 'problem')
      }
      status.classList.remove('meldung', 'problem')
      const x = new XMLHttpRequest()
      x.upload.addEventListener('progress', (p) => {
        const share = Math.round((100 * p.loaded) / p.total)
        status.textContent = share < 100 ? `${share} % übertragen` : 'Wird gespeichert'
      })
      x.addEventListener('error', () => fail('Die Übertragung ist abgebrochen. Bitte versuche es noch einmal.'))
      x.addEventListener('load', () => {
        if (x.status < 400) {
          location.assign(x.responseURL)
          return
        }
        const page = new DOMParser().parseFromString(x.responseText, 'text/html')
        fail(page.querySelector('.problem')?.textContent ?? `Das Wiki meldet einen Fehler (${x.status}).`)
      })
      x.open('POST', form.action)
      x.send(new FormData(form))
    })
  }
}
