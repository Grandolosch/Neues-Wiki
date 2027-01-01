import { copy } from './files'
import { icon } from './icons'

/**
 * Formeln, Diagramme und Tabellen kommen als lesbarer Text vom Server. Was
 * sie schöner macht, lädt nur auf Seiten, die es brauchen.
 */
export function enhance(root: ParentNode) {
  const find = <T extends HTMLElement>(selector: string) => [...root.querySelectorAll<T>(selector)]
  const formulas = find('.formel')
  const diagrams = find('pre.diagramm')
  const tables = find('.datentabelle')
  const videos = find('.youtube')
  if (formulas.length) void import('./formulas').then((m) => m.showFormulas(formulas))
  if (diagrams.length) void import('./diagrams').then((m) => m.showDiagrams(diagrams))
  if (tables.length) void import('./tables').then((m) => tables.forEach(m.enhanceTable))
  if (videos.length) void import('./youtube').then((m) => videos.forEach(m.offerVideo))
  for (const link of find<HTMLAnchorElement>('.text a')) if (link.href === location.origin + location.pathname) link.classList.add('selbst')
  for (const heading of find('.text :is(h1, h2, h3, h4, h5, h6)[id]')) heading.append(anchor(heading.id))
  for (const code of find('.text pre:not(.diagramm)')) offerCopy(code)
}

/** Beim Überfahren einer Überschrift erscheint ein Link auf diese Stelle. */
function anchor(id: string) {
  const link = document.createElement('a')
  link.className = 'anker'
  link.href = '#' + encodeURIComponent(id)
  link.title = 'Link zu diesem Abschnitt'
  link.setAttribute('aria-label', link.title)
  link.append(icon('link'))
  return link
}

function offerCopy(code: HTMLElement) {
  const text = code.textContent ?? ''
  const box = document.createElement('div')
  box.className = 'codehalter'
  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'symbol'
  button.title = 'In die Zwischenablage kopieren'
  button.setAttribute('aria-label', button.title)
  button.append(icon('copy'))
  button.addEventListener('click', () => {
    void copy(text).then((ok) => {
      if (!ok) return
      button.replaceChildren(icon('check'))
      setTimeout(() => button.replaceChildren(icon('copy')), 1500)
    })
  })
  code.replaceWith(box)
  box.append(code, button)
}
