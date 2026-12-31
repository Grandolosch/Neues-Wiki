import { isShortcut } from './shortcuts'
import { loadJSON, offerSuggestions } from './suggest'

interface Hit {
  title: string
  url: string
  kind: string
}

/** Schnellsuche in der Kopfzeile. Ohne Auswahl führt Eingabe zur Volltextsuche. */
export function enableSearch() {
  const input = document.querySelector<HTMLInputElement>('#w-suche input')
  if (!input) return
  offerSuggestions<Hit>(input, {
    min: 2,
    load: (query, signal) => loadJSON('/-/api/vorschlaege?suche=' + encodeURIComponent(query), signal),
    label: (hit) => [hit.title, hit.kind],
    choose: (hit, newTab) => {
      if (newTab) window.open(hit.url, '_blank', 'noopener')
      else location.assign(hit.url)
    },
  })
  addEventListener('keydown', (e) => {
    if (e.key !== '/' || e.altKey || !isShortcut(e)) return
    e.preventDefault()
    if (input.offsetParent) {
      input.focus()
      input.select()
    } else {
      location.assign('/-/suche') // am Handy steht nur das Symbol in der Kopfzeile
    }
  })
}

/** „Zur Fundstelle“ kann in einem zugeklappten Abschnitt liegen. */
export function revealTarget() {
  const reveal = () => {
    if (!location.hash.startsWith('#verweis-')) return
    const target = document.getElementById(location.hash.slice(1))
    if (!target) return
    for (let box = target.closest('details'); box; box = box.parentElement?.closest('details') ?? null) box.open = true
    target.scrollIntoView({ block: 'center' })
  }
  addEventListener('hashchange', reveal)
  reveal()
}

/** Vorschläge für ein Feld, in das ein Seitenname gehört. */
export function suggestPage(input: HTMLInputElement) {
  offerSuggestions<string>(input, {
    min: 2,
    load: (query, signal) => loadJSON('/-/api/seiten?suche=' + encodeURIComponent(query), signal),
    label: (page) => [page],
    choose: (page) => {
      input.value = page
    },
  })
}
