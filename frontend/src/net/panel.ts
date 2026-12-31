import { remember } from '../cookie'

const root = document.documentElement

/** Die Schaltfläche in der Kopfzeile öffnet und schließt das Netz neben dem Text. */
export function enablePanel(box: HTMLElement) {
  const wide = matchMedia('(min-width: 900px)')
  let shown = false
  const show = () => {
    if (shown) return
    shown = true
    void import('./page').then((m) => m.showPageNet(box, close))
  }
  const close = () => {
    delete root.dataset.netz
    remember('netz', null)
    localStorage.setItem('netzbreite', last)
    button?.focus()
  }
  let last = root.dataset.netz ?? localStorage.getItem('netzbreite') ?? '42'
  const button = document.querySelector<HTMLAnchorElement>('#w-netz-knopf')
  button?.addEventListener('click', (e) => {
    // Am Handy ist neben dem Text kein Platz, dort öffnet sich die eigene Ansicht.
    if (!wide.matches || e.ctrlKey || e.metaKey || e.shiftKey) return
    e.preventDefault()
    if (root.dataset.netz) {
      last = root.dataset.netz
      close()
      return
    }
    root.dataset.netz = last
    remember('netz', last)
    show()
  })
  if (root.dataset.netz && wide.matches) show()
}
