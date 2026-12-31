import type { Core, ElementDefinition, NodeSingular } from 'cytoscape'
import { remember } from '../cookie'
import { loadJSON, offerSuggestions } from '../suggest'
import { isDark, onThemeChange } from '../theme'
import { picture, ramp, type Style } from './colors'
import { button, checkbox, colorOf, connections, count, cytoscape, keep, legendBox, make, mark, menu, openPage, remembered, select, shapesFor, slider, stepName, stepOf, steps, wantsNewTab, type Choice, type Kind, type Shape } from './parts'

interface Node {
  title: string
  url: string
  kind: number
  missing?: boolean
  level: number
  degree: number
  x: number
  y: number
  props?: Record<string, string[]>
}

interface Answer {
  nodes: Node[]
  edges: [number, number, number][]
  left: number
  kinds: Kind[]
  colors: string[]
  styles: Record<string, Record<string, Style>>
  models: Choice[]
}

const defaults = {
  levels: 1,
  edges: true,
  arrows: false,
  names: true,
  others: false,
  missing: false,
  size: 1,
  distance: 1,
  color: 'status', // oder entfernung, anzahl, e:<Kategorie>
  model: 'kraft',
  legend: true,
}

const none = 'ohne Angabe'

/** Zeichnet das Netz einer Seite in box, neben dem Text oder als eigene Ansicht. */
export function showPageNet(box: HTMLElement, close?: () => void) {
  const path = box.dataset.netzSeite ?? ''
  const address = path.split('/').map(encodeURIComponent).join('/')
  const alone = 'allein' in box.dataset
  const set = remembered('netz', defaults)
  let data: Answer | null = null
  let shapes: Shape[] = []
  let cy: Core | null = null
  let running: AbortController | null = null
  const hidden = new Set<string>() // ausgeblendete Werte im Farbmodus einer Eigenschaft

  // Aufbau der Ansicht
  const bar = make('div', { className: 'netzleiste' })
  const area = make('div', { className: 'netzflaeche' })
  const drawing = make('div', { className: 'zeichnung' })
  const hint = make('p', { className: 'netzhinweis', textContent: 'Lädt …' })
  const tip = make('div', { className: 'netztipp', hidden: true })
  const status = make('p', { className: 'netzstand' })
  status.setAttribute('role', 'status')
  const [legend, legendList] = legendBox(set.legend, (open) => save('legend', open))
  const [settings, form] = menu('Einstellungen')
  area.append(drawing, hint, tip, legend)
  if (alone) {
    const input = make('input', { type: 'search', placeholder: 'Netz einer anderen Seite', autocomplete: 'off' })
    input.setAttribute('aria-label', 'Netz einer anderen Seite öffnen')
    bar.append(make('div', { className: 'suchfeld' }, input))
    offerSuggestions<{ title: string; path: string; kind: string }>(input, {
      min: 2,
      load: (q, signal) => loadJSON('/-/api/vorschlaege?suche=' + encodeURIComponent(q), signal),
      label: (hit) => [hit.title, hit.kind],
      choose: (hit, tab) => openPage('/-/netz/' + hit.path.split('/').map(encodeURIComponent).join('/'), tab),
    })
  } else {
    bar.append(make('strong', { textContent: 'Netz' }))
  }
  bar.append(settings, button('Ansicht einpassen', () => fit(true)))
  if (!alone) {
    bar.append(make('a', { className: 'klein-knopf', href: '/-/netz/' + address, textContent: 'Groß' }))
    const x = make('button', { type: 'button', className: 'schliessen', textContent: '×', title: 'Netz schließen (n)' })
    x.setAttribute('aria-label', 'Netz schließen')
    x.addEventListener('click', () => close?.())
    bar.append(x)
  }
  box.replaceChildren(bar, area, status)
  if (!alone) box.append(divider())

  function save<K extends keyof typeof defaults>(key: K, value: (typeof defaults)[K]) {
    set[key] = value
    keep('netz', set)
  }

  function fillForm(d: Answer) {
    const others = d.kinds.filter((k) => !k.main).map((k) => k.plural)
    const main = d.kinds.find((k) => k.main)!
    const change = <K extends keyof typeof defaults>(key: K, then: () => void) => (value: (typeof defaults)[K]) => {
      save(key, value)
      then()
    }
    const colors: Choice[] = [
      { id: 'status', name: 'Seitenstatus' },
      ...d.colors.map((c) => ({ id: 'e:' + c, name: c })),
      { id: 'entfernung', name: 'Entfernung' },
      { id: 'anzahl', name: 'Anzahl der Verbindungen' },
    ]
    if (!colors.some((c) => c.id === set.color)) set.color = 'status'
    form.replaceChildren(
      slider('', set.levels, [1, 5, 1], change('levels', () => void load()), (n) => `Umkreis: ${count(n, 'Ebene', 'Ebenen')}`),
      select('Farben', set.color, colors, (id) => {
        hidden.clear()
        change('color', restyle)(id)
      }),
      ...(d.models.length > 1 ? [select('Anordnung', set.model, d.models, change('model', () => void load(true)))] : []),
      checkbox('Verbindungen', set.edges, change('edges', restyle)),
      checkbox('Richtungspfeile', set.arrows, change('arrows', restyle)),
      checkbox('Alle Namen', set.names, change('names', restyle)),
      ...(others.length ? [checkbox(others.join(' und '), set.others, change('others', () => void load()))] : []),
      checkbox(`Noch nicht angelegte ${main.plural}`, set.missing, change('missing', () => void load())),
      slider('Punktgröße', set.size, [0.5, 2, 0.1], change('size', restyle)),
      slider('Abstand', set.distance, [0.5, 2.5, 0.1], change('distance', spread)),
      button('Auf Vorgaben zurücksetzen', () => {
        Object.assign(set, defaults, { legend: set.legend })
        keep('netz', set)
        hidden.clear()
        void load(true)
      }),
    )
  }

  async function load(refit = true) {
    running?.abort()
    const mine = (running = new AbortController())
    const q = new URLSearchParams({ umkreis: String(set.levels), anordnung: set.model })
    if (set.others) q.set('arten', '1')
    if (set.missing) q.set('fehlende', '1')
    try {
      const d = await loadJSON<Answer>(`/-/api/netz/${address}?${q}`, mine.signal)
      if (mine.signal.aborted) return
      const first = !data
      data = d
      shapes = shapesFor(d.kinds)
      if (first || !settings.open) fillForm(d)
      hint.hidden = true
      build()
      if (refit) {
        fit()
        grow = Math.min(2.2, Math.max(1, 0.75 / cy!.zoom()))
        restyle()
        fit()
      }
    } catch {
      if (mine.signal.aborted) return
      hint.textContent = 'Das Netz ließ sich nicht laden. Lade die Seite neu.'
      hint.hidden = false
    }
  }

  function build() {
    const d = data!
    const elements: ElementDefinition[] = d.nodes.map((n, i) => ({ data: { id: String(i), title: n.title }, position: { x: n.x * set.distance, y: n.y * set.distance } }))
    d.edges.forEach(([a, b, both], i) => elements.push({ data: { id: `e${i}`, source: String(a), target: String(b), both } }))
    tip.hidden = true
    if (cy) {
      cy.batch(() => {
        cy!.elements().remove()
        cy!.add(elements)
      })
    } else {
      cy = cytoscape({ container: drawing, elements, layout: { name: 'preset' }, minZoom: 0.05, maxZoom: 4, boxSelectionEnabled: false, autounselectify: true })
      listen(cy)
    }
    restyle()
  }

  function spread() {
    data!.nodes.forEach((n, i) => cy!.getElementById(String(i)).position({ x: n.x * set.distance, y: n.y * set.distance }))
    fit()
  }

  const category = () => (set.color.startsWith('e:') ? set.color.slice(2) : '')
  const valuesOf = (n: Node) => {
    const list = n.props?.[category()]
    return list?.length ? list : [none]
  }

  /** Sichtbar bleibt, was noch über sichtbare Punkte mit der Hauptseite verbunden ist. */
  function visible(): Set<number> {
    const d = data!
    const allowed = (i: number) => i === 0 || !category() || valuesOf(d.nodes[i]!).some((v) => !hidden.has(v))
    const near = d.nodes.map(() => [] as number[])
    for (const [a, b] of d.edges) {
      near[a]!.push(b)
      near[b]!.push(a)
    }
    const seen = new Set([0])
    for (const at of seen) for (const next of near[at]!) if (!seen.has(next) && allowed(next)) seen.add(next)
    return seen
  }

  /** In großen Netzen wachsen Punkte und Namen, damit die Übersicht lesbar bleibt. */
  let grow = 1
  function restyle() {
    if (!cy || !data) return
    const d = data
    const dark = isDark()
    const text = colorOf('text')
    const quiet = colorOf('text-leise')
    const ground = colorOf('flaeche')
    const link = colorOf('link')
    const gone = colorOf('fehlt')
    const levels = ramp(set.levels + 1, dark).reverse()
    const amounts = ramp(steps.length, dark)
    const shown = visible()

    const fill = (n: Node): string => {
      if (set.color === 'entfernung') return levels[n.level] ?? quiet
      if (set.color === 'anzahl') return amounts[stepOf(n.degree)]!
      if (category()) return quiet
      return n.missing ? gone : link
    }
    cy.batch(() => {
      cy!.nodes().forEach((e) => {
        const i = Number(e.id())
        const n = d.nodes[i]!
        const styles = category() ? valuesOf(n).filter((v) => !hidden.has(v)).flatMap((v) => d.styles[category()]?.[v] ?? []) : []
        e.data({ fill: fill(n), shape: shapes[n.kind], size: (i === 0 ? 34 : 22) * set.size * grow, picture: styles.length ? picture(styles, dark) : '', faint: n.missing ? 0.45 : 1 })
        e.toggleClass('weg', !shown.has(i)).toggleClass('mitte', i === 0).toggleClass('bild', styles.length > 0).toggleClass('stumm', !set.names && i !== 0)
      })
    })
    const base = { 'font-family': 'system-ui, sans-serif', 'font-size': 11 * grow, color: text, 'text-outline-color': ground, 'text-outline-width': 2 }
    cy.style([
      { selector: 'node', style: { ...base, label: 'data(title)', 'text-valign': 'bottom', 'text-margin-y': 4, 'text-wrap': 'wrap', 'text-max-width': `${110 * grow}px`, 'min-zoomed-font-size': 6, shape: 'data(shape)' as 'ellipse', width: 'data(size)', height: 'data(size)', 'background-color': 'data(fill)', 'background-opacity': 'data(faint)' as unknown as number, 'border-width': 1.5, 'border-color': ground } },
      { selector: '.bild', style: { 'background-image': 'data(picture)', 'background-fit': 'cover', 'background-image-opacity': 'data(faint)' as unknown as number } },
      { selector: '.mitte', style: { 'border-width': 3, 'border-color': text, 'font-weight': 'bold', 'font-size': 13 * grow } },
      { selector: '.stumm', style: { label: '' } },
      { selector: 'edge', style: { width: 1.2, 'line-color': quiet, opacity: 0.5, 'curve-style': 'straight', 'target-arrow-shape': set.arrows ? 'triangle' : 'none', 'source-arrow-shape': set.arrows ? ('none' as const) : 'none', 'target-arrow-color': quiet, 'source-arrow-color': quiet, 'arrow-scale': 0.9, display: set.edges ? 'element' : 'none' } },
      ...(set.arrows ? [{ selector: 'edge[both = 1]', style: { 'source-arrow-shape': 'triangle' as const } }] : []),
      { selector: '.blass', style: { opacity: 0.13 } },
      { selector: '.nah', style: { label: 'data(title)', 'z-index': 10 } },
      { selector: 'edge.nah', style: { label: '', opacity: 1, width: 2, 'line-color': link, 'target-arrow-color': link, 'source-arrow-color': link } },
      { selector: '.weg', style: { display: 'none' } },
    ])
    fillLegend(dark, { link, gone, quiet, levels, amounts })
    fillStatus(shown)
  }

  function fillLegend(dark: boolean, c: { link: string; gone: string; quiet: string; levels: string[]; amounts: string[] }) {
    const d = data!
    const round: Shape = 'ellipse'
    const rows: HTMLElement[] = []
    const row = (picture: HTMLCanvasElement, text: string) => rows.push(make('p', {}, picture, text))
    legendList.classList.remove('viele')
    if (set.color === 'entfernung') {
      for (let i = 0; i <= set.levels; i++) row(mark(round, c.levels[i]!, dark), i === 0 ? 'Diese Seite' : count(i, 'Schritt entfernt', 'Schritte entfernt'))
    } else if (set.color === 'anzahl') {
      steps.forEach((_, i) => row(mark(round, c.amounts[i]!, dark), `${stepName(i)} Verbindungen`))
    } else if (category()) {
      const amount = new Map<string, number>()
      for (const n of d.nodes) for (const v of valuesOf(n)) amount.set(v, (amount.get(v) ?? 0) + 1)
      const names = [...amount.keys()].sort((a, b) => Number(a === none) - Number(b === none) || a.localeCompare(b, 'de'))
      legendList.classList.toggle('viele', names.length > 12)
      for (const name of names) {
        const label = checkbox('', !hidden.has(name), (on) => {
          if (on) hidden.delete(name)
          else hidden.add(name)
          restyle()
        })
        label.append(mark(round, d.styles[category()]?.[name] ?? c.quiet, dark), `${name} `, make('small', { textContent: String(amount.get(name)) }))
        rows.push(make('p', {}, label))
      }
    } else {
      row(mark(round, c.link, dark), 'Vorhanden')
      if (d.nodes.some((n) => n.missing)) row(mark(round, c.gone, dark, true), 'Noch nicht angelegt')
    }
    const used = d.kinds.map((_, i) => i).filter((i) => d.nodes.some((n) => n.kind === i))
    if (used.length > 1) {
      const box = make('div', { className: 'formen' }, ...used.map((i) => make('p', {}, mark(shapes[i]!, c.quiet, dark), d.kinds[i]!.name)))
      rows.push(box)
    }
    const focused = document.activeElement instanceof HTMLInputElement ? [...legendList.querySelectorAll('input')].indexOf(document.activeElement) : -1
    legendList.replaceChildren(...rows)
    if (focused >= 0) legendList.querySelectorAll('input')[focused]?.focus()
  }

  function fillStatus(shown: Set<number>) {
    const d = data!
    const parts = d.kinds.map((k, i) => [k, d.nodes.filter((n, nr) => n.kind === i && shown.has(nr)).length] as const).filter(([k, n]) => n > 0 || k.main)
    const lines = d.edges.filter(([a, b]) => shown.has(a) && shown.has(b)).length
    const rows = [...parts.map(([k, n]) => count(n, k.name, k.plural)), connections(lines)]
    if (d.left) rows.push(`${d.left.toLocaleString('de-DE')} weiter entfernte Seiten sind nicht gezeigt`)
    status.textContent = rows.join(' · ')
  }

  function fit(animate = false) {
    if (!cy) return
    cy.resize()
    const shown = cy.nodes(':visible')
    if (animate && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      cy.stop()
      cy.animate({ fit: { eles: shown, padding: 35 }, duration: 200, complete: limit })
    } else {
      cy.fit(shown, 35)
      limit()
    }
  }
  function limit() {
    if (cy && cy.zoom() > 1.4) {
      cy.zoom(1.4)
      cy.center(cy.nodes(':visible'))
    }
  }

  function listen(net: Core) {
    let over: NodeSingular | null = null
    let touched = ''
    const nodeOf = (e: NodeSingular) => data!.nodes[Number(e.id())]!

    const highlight = (e: NodeSingular) => {
      over = e
      const near = e.closedNeighborhood()
      net.batch(() => {
        net.elements().addClass('blass').removeClass('nah')
        near.removeClass('blass').addClass('nah')
      })
      const n = nodeOf(e)
      const facts = [d(n.kind) + (n.missing ? ', noch nicht angelegt' : ''), n.level === 0 ? 'Diese Seite' : count(n.level, 'Schritt entfernt', 'Schritte entfernt'), connections(n.degree)]
      const list = make('dl', {}, ...Object.entries(n.props ?? {}).map(([name, values]) => make('div', {}, make('dt', { textContent: name }), make('dd', { textContent: values.join(', ') }))))
      tip.replaceChildren(make('strong', { textContent: n.title }), make('p', { textContent: facts.join(' · ') }), ...(n.props ? [list] : []))
      tip.hidden = false
      const p = e.renderedPosition()
      const x = Math.min(Math.max(8, p.x + 18), Math.max(8, area.clientWidth - tip.offsetWidth - 8))
      const below = p.y + 24
      const y = below + tip.offsetHeight < area.clientHeight ? below : Math.max(8, p.y - tip.offsetHeight - 20)
      tip.style.transform = `translate(${x}px, ${y}px)`
      drawing.style.cursor = 'pointer'
    }
    const d = (kind: number) => data!.kinds[kind]!.name
    const calm = () => {
      over = null
      tip.hidden = true
      net.elements().removeClass('blass nah')
      drawing.style.cursor = ''
    }
    net.on('mouseover', 'node', (e) => highlight(e.target as NodeSingular))
    net.on('mouseout', 'node', calm)
    net.on('pan zoom', () => {
      if (over) calm()
    })
    net.on('tap', (e) => {
      if (e.target === net) {
        touched = ''
        calm()
        return
      }
      const node = e.target as NodeSingular
      if (!node.isNode()) return
      // Am Bildschirm ohne Maus zeigt der erste Tipp die Angaben, der zweite öffnet.
      if (e.originalEvent.type.startsWith('touch') && touched !== node.id()) {
        touched = node.id()
        highlight(node)
        tip.append(make('p', {}, make('small', { textContent: 'Noch einmal tippen öffnet die Seite.' })))
        return
      }
      openPage(nodeOf(node).url, wantsNewTab(e.originalEvent))
    })
    drawing.addEventListener('mousedown', (e) => {
      if (e.button === 1 && over) e.preventDefault() // sonst beginnt das automatische Rollen
    })
    drawing.addEventListener('auxclick', (e) => {
      if (e.button === 1 && over) openPage(nodeOf(over).url, true)
    })
  }

  /** Trennlinie zwischen Text und Netz, mit Maus, Finger oder Pfeiltasten. */
  function divider(): HTMLElement {
    const root = document.documentElement
    const line = make('div', { className: 'netzgriff', tabIndex: 0, title: 'Breite ändern' })
    line.setAttribute('role', 'separator')
    line.setAttribute('aria-orientation', 'vertical')
    line.setAttribute('aria-label', 'Breite des Netzes')
    const width = (percent: number) => {
      const p = Math.round(Math.min(70, Math.max(20, percent)) / 2) * 2
      root.dataset.netz = String(p)
      root.style.removeProperty('--netz')
      remember('netz', String(p))
      line.setAttribute('aria-valuenow', String(p))
      cy?.resize()
    }
    line.setAttribute('aria-valuenow', root.dataset.netz ?? '')
    line.addEventListener('pointerdown', (e) => {
      e.preventDefault()
      line.setPointerCapture(e.pointerId)
      line.classList.add('zieht')
      const move = (m: PointerEvent) => {
        const percent = Math.min(70, Math.max(20, ((innerWidth - m.clientX) / innerWidth) * 100))
        root.style.setProperty('--netz', `${percent}vw`)
      }
      const end = (m: PointerEvent) => {
        line.removeEventListener('pointermove', move)
        line.classList.remove('zieht')
        width(((innerWidth - m.clientX) / innerWidth) * 100)
        fit()
      }
      line.addEventListener('pointermove', move)
      line.addEventListener('lostpointercapture', end, { once: true })
    })
    line.addEventListener('keydown', (e) => {
      const step = e.key === 'ArrowLeft' ? 2 : e.key === 'ArrowRight' ? -2 : 0
      if (!step) return
      e.preventDefault()
      width(Number(root.dataset.netz) + step)
    })
    return line
  }

  onThemeChange(restyle)
  void load()
}
