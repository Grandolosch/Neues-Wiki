/** Tastenkürzel gelten nicht, während jemand schreibt oder eine Zusatztaste hält. */
export function isShortcut(e: KeyboardEvent): boolean {
  // Auf deutschen Tastaturen entsteht [ mit AltGr, das als Strg + Alt gemeldet wird.
  const altGr = e.getModifierState('AltGraph')
  if (!altGr && (e.ctrlKey || e.metaKey)) return false
  const t = e.target as HTMLElement
  return !t.isContentEditable && !/^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)
}

/** Jeder Link mit data-taste ist über diese Taste erreichbar. */
export function listenForShortcuts() {
  addEventListener('keydown', (e) => {
    if (!isShortcut(e) || e.altKey || e.repeat || !/^[a-z]$/.test(e.key)) return
    const link = document.querySelector<HTMLAnchorElement>(`a[data-taste="${e.key}"]`)
    if (link) {
      e.preventDefault()
      link.click()
    } else if (e.key === 'c' && document.querySelector('.leiste a[href="/-/neu"]')) {
      location.href = '/-/neu'
    }
  })
}
