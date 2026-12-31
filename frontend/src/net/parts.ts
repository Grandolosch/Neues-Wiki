import cytoscape from 'cytoscape'
import { paint, type Style } from './colors'

// Cytoscape legt sonst eigene Stilangaben in die Seite, was die Schutzregel des
// Wikis verbietet. Die eine nötige Regel steht in netz.css.
const guard = document.createElement('meta')
guard.id = '__________cytoscape_stylesheet'
document.head.append(guard)

export interface Kind {
  name: string
  plural: string
  main?: boolean
}

export interface Choice {
  id: string
  name: string
}

export function make<K extends keyof HTMLElementTagNameMap>(tag: K, props: Partial<HTMLElementTagNameMap[K]> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
  const e = Object.assign(document.createElement(tag), props)
  e.append(...children)
  return e
}

/** Einstellungen bleiben auf dem Gerät gespeichert. */
export function remembered<T extends object>(name: string, defaults: T): T {
  let saved: unknown = null
  try {
    saved = JSON.parse(localStorage.getItem(name) ?? 'null')
  } catch {
    // unlesbar oder gesperrt, dann gelten die Vorgaben
  }
  const out = { ...defaults }
  if (saved && typeof saved === 'object') {
    for (const key of Object.keys(defaults) as (keyof T)[]) {
      const value = (saved as Partial<T>)[key]
      if (typeof value === typeof defaults[key]) out[key] = value as T[keyof T]
    }
  }
  return out
}

export function keep(name: string, value: object) {
  try {
    localStorage.setItem(name, JSON.stringify(value))
  } catch {
    // ohne Speicher gilt die Einstellung nur für diese Ansicht
  }
}

export function checkbox(label: string, on: boolean, change: (on: boolean) => void): HTMLLabelElement {
  const input = make('input', { type: 'checkbox', checked: on })
  input.addEventListener('change', () => change(input.checked))
  return make('label', {}, input, label)
}

export function slider(label: string, value: number, [min, max, step]: readonly [number, number, number], change: (value: number) => void, show?: (value: number) => string): HTMLLabelElement {
  const input = make('input', { type: 'range', min: String(min), max: String(max), step: String(step), value: String(value) })
  const text = make('span', { textContent: show ? show(value) : label })
  input.addEventListener('input', () => {
    if (show) text.textContent = show(input.valueAsNumber)
    change(input.valueAsNumber)
  })
  return make('label', {}, text, input)
}

export function select(label: string, value: string, choices: Choice[], change: (id: string) => void): HTMLLabelElement {
  const box = make('select', {}, ...choices.map((c) => make('option', { value: c.id, textContent: c.name, selected: c.id === value })))
  box.addEventListener('change', () => change(box.value))
  return make('label', {}, label, box)
}

/** Aufklappbares Feld in der Leiste. Escape und ein Klick daneben schließen es. */
export function menu(label: string): [HTMLDetailsElement, HTMLDivElement] {
  const inside = make('div')
  const box = make('details', { className: 'netzmenue' }, make('summary', { textContent: label }), inside)
  document.addEventListener('pointerdown', (e) => {
    if (box.open && !box.contains(e.target as Node)) box.open = false
  })
  box.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !box.open) return
    e.stopPropagation()
    box.open = false
    box.querySelector('summary')?.focus()
  })
  return [box, inside]
}

export function button(label: string, click: () => void): HTMLButtonElement {
  const b = make('button', { type: 'button', className: 'klein-knopf', textContent: label })
  b.addEventListener('click', click)
  return b
}

/** Klappbarer Kasten unten links, der sich merkt, ob er offen ist. */
export function legendBox(open: boolean, change: (open: boolean) => void): [HTMLDetailsElement, HTMLDivElement] {
  const inside = make('div')
  const box = make('details', { className: 'netzlegende', open }, make('summary', { textContent: 'Legende' }), inside)
  box.addEventListener('toggle', () => change(box.open))
  return [box, inside]
}

/** Löst eine Farbe des Stylesheets auf, damit die Zeichenfläche sie versteht. */
export function colorOf(name: string): string {
  const probe = make('span')
  probe.style.color = `var(--${name})`
  document.body.append(probe)
  const color = getComputedStyle(probe).color
  probe.remove()
  return color
}

export const shapes = ['diamond', 'rectangle', 'triangle', 'hexagon', 'pentagon', 'star'] as const
export type Shape = 'ellipse' | (typeof shapes)[number]

/** Jede Seitenart hat eine eigene Form. Die Hauptart ist rund. */
export function shapesFor(kinds: Kind[]): Shape[] {
  let next = 0
  return kinds.map((k) => (k.main ? 'ellipse' : shapes[next++ % shapes.length]!))
}

const corners: Record<Shape, [number, number][]> = {
  ellipse: [],
  diamond: [[0, -1], [1, 0], [0, 1], [-1, 0]],
  rectangle: [[-0.85, -0.85], [0.85, -0.85], [0.85, 0.85], [-0.85, 0.85]],
  triangle: [[0, -1], [1, 0.9], [-1, 0.9]],
  hexagon: [[-0.5, -0.9], [0.5, -0.9], [1, 0], [0.5, 0.9], [-0.5, 0.9], [-1, 0]],
  pentagon: [[0, -1], [1, -0.2], [0.6, 1], [-0.6, 1], [-1, -0.2]],
  star: [[0, -1], [0.3, -0.3], [1, -0.3], [0.4, 0.2], [0.65, 1], [0, 0.5], [-0.65, 1], [-0.4, 0.2], [-1, -0.3], [-0.3, -0.3]],
}

/** Umriss einer Form mit Mitte und halber Breite. */
export function outline(g: CanvasRenderingContext2D, shape: Shape, x: number, y: number, r: number) {
  if (shape === 'ellipse') g.arc(x, y, r, 0, 2 * Math.PI)
  else for (const [dx, dy] of corners[shape]) g.lineTo(x + r * dx, y + r * dy)
  g.closePath()
}

/** Kleines Bild für eine Zeile der Legende. */
export function mark(shape: Shape, fill: string | Style, dark: boolean, faint = false): HTMLCanvasElement {
  const canvas = make('canvas', { width: 36, height: 36 })
  const g = canvas.getContext('2d')
  if (!g) return canvas
  if (typeof fill !== 'string') {
    paint(canvas, [fill], dark)
    g.globalCompositeOperation = 'destination-in'
  }
  g.fillStyle = typeof fill === 'string' ? fill : '#000'
  if (faint) g.globalAlpha = 0.5
  g.beginPath()
  outline(g, shape, 18, 18, 15)
  g.fill()
  return canvas
}

export const count = (n: number, one: string, many: string) => `${n.toLocaleString('de-DE')} ${n === 1 ? one : many}`

export const connections = (n: number) => count(n, 'Verbindung', 'Verbindungen')

/** Grenzen der Farbstufen für die Anzahl der Verbindungen. */
export const steps = [1, 3, 6, 11, 21] as const
export const stepOf = (degree: number) => Math.max(0, steps.filter((s) => degree >= s).length - 1)
export const stepName = (i: number) => (i === steps.length - 1 ? `ab ${steps[i]}` : i === 0 ? '0 bis 2' : `${steps[i]} bis ${steps[i + 1]! - 1}`)

export function openPage(url: string, newTab: boolean) {
  if (newTab) window.open(url, '_blank', 'noopener')
  else location.assign(url)
}

export const wantsNewTab = (e: Event | undefined) => e instanceof MouseEvent && (e.shiftKey || e.ctrlKey || e.metaKey || e.button === 1)

export { cytoscape }
