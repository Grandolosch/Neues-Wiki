import type { Core, NodeSingular } from 'cytoscape'
import { offerSuggestions } from '../suggest'
import { icon } from '../icons'
import { isDark, onThemeChange } from '../theme'
import { ramp } from './colors'
import { button, checkbox, colorOf, connections, count, cytoscape, keep, legendBox, make, mark, openPage, outline, remembered, select, settingsPanel, shapesFor, slider, stepName, stepOf, steps, wantsNewTab, type Choice, type Kind } from './parts'

interface Answer {
  paths: string[]
  kind: number[]
  missing: number[]
  xy: number[]
  edges: number[]
  kinds: Kind[]
  models: Choice[]
}

const defaults = { color: 'status', missing: true, others: true, edges: true, names: true, size: 1, line: 1, model: 'kraft', legend: true }

const titleOf = (path: string) => path.slice(path.lastIndexOf('/') + 1)
const urlOf = (path: string) => '/' + path.split('/').map(encodeURIComponent).join('/')
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/**
 * Das globale Netz. Punkte und Bedienung übernimmt Cytoscape. Die Linien
 * zeichnen wir selbst als Bild dahinter, denn Zehntausende einzelne Linien
 * machen jede Bewegung zäh.
 */
export async function showMap(box: HTMLElement) {
  const set = remembered('karte', defaults)
  const bar = make('div', { className: 'netzleiste' })
  const input = make('input', { type: 'search', placeholder: `${box.dataset.art} suchen`, autocomplete: 'off' })
  input.setAttribute('aria-label', 'Seite im Netz suchen')
  const area = make('div', { className: 'netzflaeche' })
  const drawing = make('div', { className: 'zeichnung' })
  const lines = make('canvas')
  const rays = make('canvas')
  const hint = make('p', { className: 'netzhinweis', textContent: 'Das Netz lädt …' })
  hint.setAttribute('role', 'status')
  const tip = make('div', { className: 'netztipp', hidden: true })
  const status = make('p', { className: 'netzstand' })
  status.setAttribute('role', 'status')
  const [legend, legendList, legendTitle] = legendBox(set.legend, (open) => save('legend', open))
  const { gear, panel, form } = settingsPanel()
  const card = make('section', { className: 'steckbrief', hidden: true })
  card.setAttribute('aria-label', 'Steckbrief')
  area.append(lines, drawing, rays, legend, tip, card, hint)
  const fitAll = () => void (cy && glide({ fit: { eles: cy.nodes(':visible'), padding: 30 } }))
  const find = button(`${box.dataset.art} anzeigen`, () => {
    const hit = input.value.trim() ? matches(input.value)[0] : undefined
    if (hit !== undefined) pick(hit, true)
  }, 'haupt')
  bar.append(make('div', { className: 'suchfeld' }, input), find, button('Ansicht einpassen', fitAll), gear)
  const head = box.querySelector<HTMLElement>('.netzkopf')!
  head.append(bar)
  box.replaceChildren(head, status, area, panel, make('p', { className: 'netzhilfe', textContent: 'Mausrad: zoomen · Ziehen: verschieben · Linksklick: Steckbrief und Verbindungen · Esc: zurück zur Übersicht · Umschalt + Linksklick oder mittlere Maustaste: separat öffnen' }))

  function save<K extends keyof typeof defaults>(key: K, value: (typeof defaults)[K]) {
    set[key] = value
    keep('karte', set)
  }

  let data: Answer
  let cy: Core | null = null
  let nodes: NodeSingular[] = []
  let near: number[][] = []
  let gone = new Set<number>()
  let hidden: boolean[] = []
  let focus = -1
  let named = new Set<number>() // Punkte, deren Name gerade zu sehen ist
  let byDegree: number[] = []
  const margin = 0.25 // die Linien reichen so weit über den sichtbaren Ausschnitt hinaus
  let drawn = { x: 0, y: 0, zoom: 1 } // Ansicht, zu der das Bild der Linien gehört
  let turn = 0
  let timer = 0
  let colors = { link: '', text: '', ground: '', red: '', quiet: '', amounts: [] as string[] }

  const load = async (model: string, signal?: AbortSignal): Promise<Answer> => {
    const r = await fetch('/-/api/netz?anordnung=' + encodeURIComponent(model), signal ? { signal } : {})
    if (!r.ok) throw new Error(String(r.status))
    return (await r.json()) as Answer
  }
  try {
    data = await load(set.model)
  } catch {
    hint.textContent = 'Das Netz ließ sich nicht laden. Lade die Seite neu.'
    return
  }
  if (data.paths.length === 0) {
    hint.textContent = 'Noch gibt es keine Seiten. Das Netz entsteht aus den Links zwischen ihnen.'
    return
  }
  if (!data.models.some((m) => m.id === set.model)) set.model = 'kraft'
  const shapes = shapesFor(data.kinds)
  const titles = data.paths.map(titleOf)
  const folded = titles.map(fold)
  let grow = 1 // Punkte und Namen wachsen mit der Karte, damit die Übersicht lesbar bleibt
  const size = (i: number) => (11 + 2 * Math.sqrt(near[i]!.length)) * set.size * Math.min(grow, 1.8)

  function prepare() {
    gone = new Set(data.missing)
    near = data.paths.map(() => [])
    for (let i = 0; i < data.edges.length; i += 2) {
      near[data.edges[i]!]!.push(data.edges[i + 1]!)
      near[data.edges[i + 1]!]!.push(data.edges[i]!)
    }
    byDegree = data.paths.map((_, i) => i).sort((a, b) => near[b]!.length - near[a]!.length)
  }
  prepare()

  // Aufbau
  hint.hidden = true
  cy = cytoscape({
    container: drawing,
    elements: data.paths.map((_, i) => ({ data: { id: String(i), title: titles[i] }, position: { x: data.xy[2 * i]!, y: data.xy[2 * i + 1]! } })),
    layout: { name: 'preset' },
    minZoom: 0.01,
    maxZoom: 4,
    autoungrabify: true,
    autounselectify: true,
    boxSelectionEnabled: false,
    textureOnViewport: data.paths.length > 3000, // Während der Bewegung wandert ein Bild mit
  })
  const net = cy
  nodes = data.paths.map((_, i) => net.getElementById(String(i)) as NodeSingular)
  fillForm()
  overview()
  drawLines()

  function overview() {
    net.fit(undefined, 30)
    grow = Math.min(2.6, Math.max(1, 0.85 / net.zoom()))
    restyle()
    net.fit(net.nodes(':visible'), 30)
    if (net.zoom() > 1.4) {
      net.zoom(1.4)
      net.center(net.nodes(':visible'))
    }
  }

  function fillForm() {
    const main = data.kinds.find((k) => k.main)!
    const others = data.kinds.filter((k) => !k.main).map((k) => k.plural)
    const change = <K extends keyof typeof defaults>(key: K, then: () => void) => (value: (typeof defaults)[K]) => {
      save(key, value)
      then()
    }
    form.replaceChildren(
      select('Layoutmodell', set.model, data.models, (id) => void arrange(id)),
      select('Farbmodus', set.color, [{ id: 'status', name: 'Vorhanden oder noch nicht angelegt' }, { id: 'anzahl', name: 'Anzahl der Verbindungen' }], change('color', restyle)),
      ...(others.length ? [checkbox(others.join(' und ') + ' anzeigen', set.others, change('others', restyle))] : []),
      checkbox(`Nicht angelegte ${main.plural} anzeigen`, set.missing, change('missing', restyle)),
      checkbox('Verbindungen anzeigen', set.edges, change('edges', drawLines)),
      checkbox('Namen anzeigen', set.names, change('names', restyle)),
      slider('Knotengröße', set.size, [0.4, 3, 0.1], change('size', restyle)),
      slider('Verbindungsstärke', set.line, [0.2, 3, 0.1], change('line', drawLines)),
      button('Ansicht einpassen', fitAll, 'einpassen', icon('expand-arrows-alt')),
    )
  }

  async function arrange(model: string) {
    const stop = new AbortController()
    const cancel = button('Abbrechen', () => stop.abort())
    const timer = window.setTimeout(() => {
      hint.replaceChildren('Die Anordnung wird berechnet …', cancel)
      hint.hidden = false
    }, 150)
    try {
      data = await load(model, stop.signal)
      save('model', model)
      if (data.paths.length !== nodes.length || data.paths.some((p, i) => titleOf(p) !== titles[i])) {
        location.reload() // inzwischen sind Seiten dazugekommen
        return
      }
      prepare()
      net.batch(() => nodes.forEach((n, i) => n.position({ x: data.xy[2 * i]!, y: data.xy[2 * i + 1]! })))
      overview()
      hint.hidden = true
    } catch {
      hint.hidden = stop.signal.aborted
      if (!stop.signal.aborted) hint.textContent = 'Die Anordnung ließ sich nicht berechnen.'
      fillForm()
    } finally {
      clearTimeout(timer)
    }
  }

  function fillOf(i: number): string {
    return set.color === 'anzahl' ? colors.amounts[stepOf(near[i]!.length)]! : gone.has(i) ? colors.red : colors.link
  }

  function restyle() {
    const dark = isDark()
    const { text, ground, link, red, quiet, amounts } = (colors = { text: colorOf('text'), ground: colorOf('netz-schild'), link: colorOf('karte-da'), red: colorOf('karte-fehlt'), quiet: colorOf('netz-name'), amounts: ramp(steps.length, dark) })
    hidden = data.paths.map((_, i) => (!set.missing && gone.has(i)) || (!set.others && !data.kinds[data.kind[i]!]!.main))
    net.batch(() => {
      nodes.forEach((n, i) => {
        n.data({ size: size(i), fill: fillOf(i), shape: shapes[data.kind[i]!], faint: 0.95 })
        n.toggleClass('weg', hidden[i]!)
      })
    })
    net.style([
      { selector: 'node', style: { width: 'data(size)', height: 'data(size)', shape: 'data(shape)' as 'ellipse', 'background-color': 'data(fill)', 'background-opacity': 'data(faint)' as unknown as number, label: '', 'font-family': 'Helvetica, Arial, sans-serif', 'font-size': 12 * grow, 'min-zoomed-font-size': 7, color: text, 'text-background-color': ground, 'text-background-opacity': 0.9, 'text-background-padding': '2px', 'text-valign': 'bottom', 'text-margin-y': 4 } },
      { selector: '.name', style: { label: 'data(title)' } },
      { selector: '.weg', style: { display: 'none' } },
    ])
    const row = (picture: HTMLCanvasElement, name: string) => make('p', {}, picture, name)
    const rows = set.color === 'anzahl' ? steps.map((_, i) => row(mark('ellipse', amounts[i]!, dark), `${stepName(i)} Verbindungen`)) : [row(mark('ellipse', link, dark), 'Vorhanden'), row(mark('ellipse', red, dark), 'Noch nicht angelegt')]
    const used = data.kinds.map((_, i) => i).filter((i) => data.kind.includes(i))
    if (used.length > 1) rows.push(make('div', { className: 'formen' }, ...used.map((i) => row(mark(shapes[i]!, quiet, dark), data.kinds[i]!.name))) as HTMLParagraphElement)
    legendTitle.textContent = set.color === 'anzahl' ? 'Anzahl der Verbindungen' : 'Seitenstatus'
    legendList.replaceChildren(...rows)
    let points = 0
    let edges = 0
    for (const h of hidden) if (!h) points++
    for (let i = 0; i < data.edges.length; i += 2) if (!hidden[data.edges[i]!] && !hidden[data.edges[i + 1]!]) edges++
    status.textContent = `${count(points, 'Knoten', 'Knoten')} · ${connections(edges)} · vorbereitete Anordnung`
    drawLines()
  }

  // Die Linien entstehen in kleinen Stücken im Hintergrund und erscheinen als
  // fertiges Bild. Während einer Bewegung wandert das alte Bild mit.

  function follow() {
    const { x, y } = net.pan()
    const f = net.zoom() / drawn.zoom
    lines.style.transform = `translate(${x - drawn.x * f}px, ${y - drawn.y * f}px) scale(${f}) translate(${-margin * 100}%, ${-margin * 100}%)`
    drawRays()
    clearTimeout(timer)
    timer = window.setTimeout(drawLines, 120)
  }

  /** Zeigt so viele Namen, wie ohne Überlappung Platz haben, die wichtigsten zuerst. */
  function placeNames() {
    const next = new Set<number>()
    const z = net.zoom()
    const font = 12 * grow * z
    if (set.names && font >= 7) {
      const { x, y } = net.pan()
      const cell = 60
      const taken = new Map<number, [number, number, number, number][]>()
      for (const i of byDegree) {
        if (hidden[i]) continue
        const px = data.xy[2 * i]! * z + x
        const py = data.xy[2 * i + 1]! * z + y
        if (px < -50 || py < -20 || px > area.clientWidth + 50 || py > area.clientHeight + 20) continue
        const half = titles[i]!.length * font * 0.28 + 3
        const top = py + (size(i) * z) / 2
        const box: [number, number, number, number] = [px - half, top, px + half, top + font * 1.3]
        const cells: number[] = []
        for (let cx = Math.floor(box[0] / cell); cx <= Math.floor(box[2] / cell); cx++) for (let cy = Math.floor(box[1] / cell); cy <= Math.floor(box[3] / cell); cy++) cells.push(cx * 10007 + cy)
        if (cells.some((c) => taken.get(c)?.some((b) => b[0] < box[2] && b[2] > box[0] && b[1] < box[3] && b[3] > box[1]))) continue
        for (const c of cells) {
          const list = taken.get(c)
          if (list) list.push(box)
          else taken.set(c, [box])
        }
        next.add(i)
      }
    }
    net.batch(() => {
      for (const i of named) if (!next.has(i)) nodes[i]!.removeClass('name')
      for (const i of next) if (!named.has(i)) nodes[i]!.addClass('name')
    })
    named = next
  }

  function drawLines() {
    clearTimeout(timer)
    placeNames()
    const mine = ++turn
    const w = area.clientWidth
    const h = area.clientHeight
    const at = { ...net.pan(), zoom: net.zoom() }
    const scale = Math.min(devicePixelRatio, 2)
    const next = make('canvas', { width: Math.ceil(w * (1 + 2 * margin) * scale), height: Math.ceil(h * (1 + 2 * margin) * scale) })
    const g = next.getContext('2d')
    if (!g || !w || !h) return
    const offX = at.x + w * margin
    const offY = at.y + h * margin
    g.setTransform(scale * at.zoom, 0, 0, scale * at.zoom, scale * offX, scale * offY)
    const left = -offX / at.zoom
    const top = -offY / at.zoom
    const right = left + next.width / scale / at.zoom
    const bottom = top + next.height / scale / at.zoom
    g.strokeStyle = colors.quiet
    g.lineWidth = Math.max(0.5, Math.min(1.4, 2.2 * at.zoom)) * set.line / at.zoom
    // Je mehr Linien, desto durchscheinender, sonst wird daraus eine Fläche.
    g.globalAlpha = Math.min(1, Math.max(0.05, Math.min(0.45, 9 / Math.sqrt(data.edges.length / 2 + 1) + 0.25 * at.zoom)) * Math.sqrt(set.line))
    const { edges, xy } = data
    let i = set.edges ? 0 : edges.length
    const part = () => {
      if (mine !== turn) return
      const until = performance.now() + 9
      while (i < edges.length && performance.now() < until) {
        g.beginPath()
        for (const end = Math.min(edges.length, i + 1000); i < end; i += 2) {
          const a = edges[i]!
          const b = edges[i + 1]!
          if (hidden[a] || hidden[b]) continue
          const ax = xy[2 * a]!
          const ay = xy[2 * a + 1]!
          const bx = xy[2 * b]!
          const by = xy[2 * b + 1]!
          if ((ax < left && bx < left) || (ax > right && bx > right) || (ay < top && by < top) || (ay > bottom && by > bottom)) continue
          g.moveTo(ax, ay)
          g.lineTo(bx, by)
        }
        g.stroke()
      }
      if (i < edges.length) {
        requestAnimationFrame(part)
        return
      }
      lines.width = next.width
      lines.height = next.height
      lines.style.width = `${next.width / scale}px`
      lines.style.height = `${next.height / scale}px`
      lines.getContext('2d')?.drawImage(next, 0, 0)
      drawn = at
      const { x, y } = net.pan()
      const f = net.zoom() / drawn.zoom
      lines.style.transform = `translate(${x - at.x * f}px, ${y - at.y * f}px) scale(${f}) translate(${-(w * margin)}px, ${-(h * margin)}px)`
    }
    part()
    drawRays()
  }

  /**
   * Hebt die gewählte Seite hervor. Alles andere verblasst als Ganzes, und
   * nur sie und ihre Nachbarn zeichnen wir darüber noch einmal kräftig.
   */
  function drawRays() {
    const on = focus >= 0
    lines.style.opacity = on ? '0.35' : ''
    drawing.style.opacity = on ? '0.22' : ''
    rays.hidden = !on
    if (!on) return
    const scale = Math.min(devicePixelRatio, 2)
    const w = Math.round(area.clientWidth * scale)
    const h = Math.round(area.clientHeight * scale)
    if (rays.width !== w || rays.height !== h) {
      rays.width = w
      rays.height = h
      rays.style.width = `${area.clientWidth}px`
      rays.style.height = `${area.clientHeight}px`
    }
    const g = rays.getContext('2d')
    if (!g) return
    const { x, y } = net.pan()
    const z = net.zoom()
    g.setTransform(1, 0, 0, 1, 0, 0)
    g.clearRect(0, 0, w, h)
    g.setTransform(scale, 0, 0, scale, 0, 0)
    const at = (i: number) => [data.xy[2 * i]! * z + x, data.xy[2 * i + 1]! * z + y] as const
    const [cx, middle] = at(focus)
    const around = near[focus]!.filter((n) => !hidden[n])
    g.strokeStyle = colors.link
    g.lineWidth = 1.5 * set.line
    g.beginPath()
    for (const n of around) {
      g.moveTo(cx, middle)
      g.lineTo(...at(n))
    }
    g.stroke()
    const inside = (n: number) => {
      const [px, py] = at(n)
      return px > -40 && py > -40 && px < area.clientWidth + 40 && py < area.clientHeight + 40
    }
    const point = (n: number) => {
      const [px, py] = at(n)
      g.fillStyle = fillOf(n)
      g.beginPath()
      outline(g, shapes[data.kind[n]!]!, px, py, Math.max(3, (size(n) * z) / 2))
      g.fill()
    }
    for (const n of around) if (inside(n)) point(n)
    point(focus)
    g.strokeStyle = colors.text
    g.lineWidth = 3
    g.stroke()
    // Namen, soweit sie Platz haben
    g.textAlign = 'center'
    g.textBaseline = 'top'
    g.lineJoin = 'round'
    g.strokeStyle = colors.ground
    g.fillStyle = colors.text
    const taken: [number, number, number, number][] = []
    for (const n of [focus, ...[...around].sort((a, b) => near[b]!.length - near[a]!.length).slice(0, 80)]) {
      if (!inside(n)) continue
      g.font = `${n === focus ? 'bold 15px' : '12px'} Helvetica, Arial, sans-serif`
      const [px, py] = at(n)
      const top = py + Math.max(3, (size(n) * z) / 2) + 3
      const half = g.measureText(titles[n]!).width / 2 + 2
      if (taken.some((b) => b[0] < px + half && b[2] > px - half && b[1] < top + 16 && b[3] > top)) continue
      taken.push([px - half, top, px + half, top + 16])
      g.lineWidth = 3
      g.strokeText(titles[n]!, px, top)
      g.fillText(titles[n]!, px, top)
    }
  }

  /** Treffer der Suche, am Anfang des Namens zuerst. */
  function matches(query: string): number[] {
    const q = fold(query.trim())
    const rank = (i: number) => (folded[i]!.startsWith(q) ? 0 : folded[i]!.includes(' ' + q) ? 1 : 2)
    const hits = folded.flatMap((t, i) => (!hidden[i] && t.includes(q) ? [i] : []))
    return hits.sort((a, b) => rank(a) - rank(b) || near[b]!.length - near[a]!.length)
  }

  // Bedienung
  function glide(to: Parameters<Core['animate']>[0]) {
    net.stop()
    net.animate({ ...to, duration: matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 250 })
  }

  function pick(i: number, center: boolean) {
    focus = i
    drawRays()
    showCard(i)
    if (center) glide({ center: { eles: nodes[i]! }, zoom: Math.max(net.zoom(), 1.1 / grow) })
  }

  function deselect() {
    if (focus < 0) return
    focus = -1
    card.hidden = true
    drawRays()
  }

  function showCard(i: number) {
    const most = 300
    const list = [...near[i]!].sort((a, b) => near[b]!.length - near[a]!.length || titles[a]!.localeCompare(titles[b]!, 'de'))
    const x = make('button', { type: 'button', className: 'schliessen', textContent: '×' })
    x.setAttribute('aria-label', 'Steckbrief schließen')
    x.addEventListener('click', deselect)
    card.replaceChildren(
      x,
      make('h2', { textContent: titles[i]! }),
      make('p', { className: gone.has(i) ? 'seitenstand leer' : 'seitenstand', textContent: gone.has(i) ? 'Seite noch nicht angelegt' : 'Wiki-Seite vorhanden' }),
      make('a', { className: 'oeffnen', href: urlOf(data.paths[i]!), textContent: 'Wiki-Seite öffnen ↗' }),
      make('h3', {}, 'Direkte Verbindungen ', make('span', { textContent: String(near[i]!.length) })),
      make('p', { className: 'leise', textContent: 'Nach Vernetzung sortiert · Klick wechselt den Fokus' }),
      make(
        'ul',
        {},
        ...list.slice(0, most).map((n) => {
          const b = make('button', { type: 'button' }, make('span', { textContent: titles[n]!, className: gone.has(n) ? 'fehlt' : '' }), make('small', { textContent: String(near[n]!.length) }))
          b.addEventListener('click', (e) => {
            if (wantsNewTab(e)) openPage(urlOf(data.paths[n]!), true)
            else pick(n, true)
          })
          return make('li', {}, b)
        }),
        ...(list.length > most ? [make('li', { textContent: `und ${list.length - most} weitere` })] : []),
      ),
    )
    card.hidden = false
  }

  let over = -1
  net.on('mouseover', 'node', (e) => {
    over = Number((e.target as NodeSingular).id())
    tip.replaceChildren(make('strong', { textContent: titles[over]! }), make('p', { textContent: connections(near[over]!.length) }))
    tip.hidden = false
    const p = (e.target as NodeSingular).renderedPosition()
    const x = Math.min(p.x + 14, Math.max(8, area.clientWidth - tip.offsetWidth - 8))
    const y = p.y + 14 + tip.offsetHeight < area.clientHeight ? p.y + 14 : p.y - tip.offsetHeight - 14
    tip.style.transform = `translate(${x}px, ${y}px)`
    drawing.style.cursor = 'pointer'
  })
  const leave = () => {
    over = -1
    tip.hidden = true
    drawing.style.cursor = ''
  }
  net.on('mouseout', 'node', leave)
  net.on('viewport', () => {
    if (over >= 0) leave()
    follow()
  })
  net.on('tap', (e) => {
    if (e.target === net) return deselect()
    const i = Number((e.target as NodeSingular).id())
    if (wantsNewTab(e.originalEvent)) openPage(urlOf(data.paths[i]!), true)
    else pick(i, false)
  })
  drawing.addEventListener('mousedown', (e) => {
    if (e.button === 1 && over >= 0) e.preventDefault()
  })
  drawing.addEventListener('auxclick', (e) => {
    if (e.button === 1 && over >= 0) openPage(urlOf(data.paths[over]!), true)
  })
  addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && focus >= 0 && !e.defaultPrevented) deselect()
  })
  offerSuggestions<number>(input, {
    min: 1,
    load: (query) => {
      return Promise.resolve(matches(query).slice(0, 8))
    },
    label: (i) => [titles[i]!, data.kinds[data.kind[i]!]!.name + (gone.has(i) ? ', noch nicht angelegt' : '')],
    choose: (i, tab) => {
      if (tab) openPage(urlOf(data.paths[i]!), true)
      else {
        input.value = titles[i]!
        pick(i, true)
      }
    },
  })
  onThemeChange(restyle)
  new ResizeObserver(() => {
    net.resize()
    drawLines()
  }).observe(area)
}
