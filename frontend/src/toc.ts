import { remember } from './cookie'
import { isShortcut } from './shortcuts'

/** Hebt im Inhaltsverzeichnis den Abschnitt hervor, der gerade zu lesen ist. */
export function followHeadings() {
  const links = [...document.querySelectorAll<HTMLAnchorElement>('.verzeichnis.breit a')]
  const targets = links.flatMap((link) => {
    const heading = document.getElementById(decodeURIComponent(link.hash.slice(1)))
    return heading ? [{ link, heading }] : []
  })
  if (targets.length === 0) return

  let waiting = false
  const update = () => {
    waiting = false
    const atEnd = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2
    const passed = targets.filter(({ heading }) => heading.getBoundingClientRect().top < 120)
    const current = atEnd && window.scrollY > 0 ? targets.at(-1) : (passed.at(-1) ?? targets[0])
    for (const { link } of targets) {
      if (link === current?.link) link.setAttribute('aria-current', 'location')
      else link.removeAttribute('aria-current')
    }
  }
  const schedule = () => {
    if (!waiting) {
      waiting = true
      requestAnimationFrame(update)
    }
  }
  addEventListener('scroll', schedule, { passive: true })
  addEventListener('resize', schedule, { passive: true })
  update()
}

/** Die Taste ] blendet das Inhaltsverzeichnis am rechten Rand aus und ein. */
export function toggleContents() {
  addEventListener('keydown', (e) => {
    if (e.key !== ']' || !isShortcut(e) || !document.querySelector('.verzeichnis.breit')) return
    const root = document.documentElement
    const off = root.dataset.verzeichnis !== 'zu'
    root.dataset.verzeichnis = off ? 'zu' : ''
    remember('verzeichnis', off ? 'zu' : null)
  })
}
