import { remember } from '../cookie'

const root = document.documentElement

/** Die Schaltfläche neben dem Titel öffnet und schließt das Netz neben dem Text. */
export function enablePanel(box: HTMLElement) {
  const button = document.querySelector<HTMLAnchorElement>('#w-netz-knopf')
  let last = root.dataset.netz ?? localStorage.getItem('netzbreite') ?? '60'
  let shown = false
  const show = () => {
    button?.setAttribute('aria-expanded', 'true')
    if (shown) return
    shown = true
    void import('./page').then((m) => m.showPageNet(box))
  }
  button?.addEventListener('click', (e) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey) return
    e.preventDefault()
    if (root.dataset.netz) {
      last = root.dataset.netz
      delete root.dataset.netz
      remember('netz', null)
      localStorage.setItem('netzbreite', last)
      button.setAttribute('aria-expanded', 'false')
      return
    }
    root.dataset.netz = last
    remember('netz', last)
    show()
    // Auf schmalen Bildschirmen steht das Netz unter dem Text.
    if (!matchMedia('(min-width: 992px)').matches) box.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
  if (root.dataset.netz) show()
}
