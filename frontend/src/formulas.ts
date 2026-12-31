import katex from 'katex'
import 'katex/dist/katex.min.css'

export function showFormulas(list: HTMLElement[]) {
  for (const el of list) {
    const tex = el.textContent ?? ''
    try {
      katex.render(tex, el, { displayMode: el.classList.contains('abgesetzt'), trust: false, maxExpand: 1000, maxSize: 50 })
    } catch (e) {
      el.textContent = tex
      el.classList.add('fehlerhaft')
      el.title = 'Diese Formel ist nicht lesbar: ' + (e instanceof Error ? e.message : String(e))
    }
  }
}
