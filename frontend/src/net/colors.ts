/** Eine Darstellung der Legende: Farbton, Abstufung und Muster. */
export interface Style {
  h: number
  t: number
  m: number
}

// Helligkeit und Buntheit der Abstufungen für helles und dunkles Design, dazu
// die Farbe der Muster. Dieselben Zahlen stehen in farben.css.
const tones = [
  { light: [0.62, 0.14, '#fff'], dark: [0.7, 0.13, '#000'] },
  { light: [0.42, 0.11, '#fff'], dark: [0.5, 0.12, '#fff'] },
  { light: [0.8, 0.1, '#000'], dark: [0.87, 0.08, '#000'] },
  { light: [0.55, 0.045, '#fff'], dark: [0.63, 0.04, '#000'] },
] as const

/** Rechnet eine Farbe aus dem Farbraum OKLCH in eine hexadezimale Angabe um. */
export function oklch(l: number, c: number, h: number): string {
  const a = c * Math.cos((h * Math.PI) / 180)
  const b = c * Math.sin((h * Math.PI) / 180)
  const x = (l + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const y = (l - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const z = (l - 0.0894841775 * a - 1.291485548 * b) ** 3
  const linear = [
    4.0767416621 * x - 3.3077115913 * y + 0.2309699292 * z,
    -1.2684380046 * x + 2.6097574011 * y - 0.3413193965 * z,
    -0.0041960863 * x - 0.7034186147 * y + 1.707614701 * z,
  ]
  return (
    '#' +
    linear
      .map((v) => {
        const s = v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055
        return Math.round(255 * Math.min(1, Math.max(0, s)))
          .toString(16)
          .padStart(2, '0')
      })
      .join('')
  )
}

/** Abstufungen einer Farbe für Mengen und Entfernungen, von wenig nach viel. */
export function ramp(steps: number, dark: boolean): string[] {
  return Array.from({ length: steps }, (_, i) => {
    const part = steps === 1 ? 1 : i / (steps - 1)
    return dark ? oklch(0.42 + 0.46 * part, 0.07 + 0.03 * part, 235) : oklch(0.82 - 0.47 * part, 0.07 + 0.04 * part, 240)
  })
}

function paintPattern(g: CanvasRenderingContext2D, size: number, pattern: number, color: string) {
  const step = size / 4
  g.strokeStyle = g.fillStyle = color
  g.lineWidth = size / 11
  g.beginPath()
  for (let i = -4; i < 9; i++) {
    const at = (i + 0.5) * step
    if (pattern === 1) (g.moveTo(0, at), g.lineTo(size, at))
    else if (pattern === 2) (g.moveTo(at, 0), g.lineTo(at, size))
    else if (pattern === 3) (g.moveTo(at, 0), g.lineTo(at - size, size))
    else if (pattern === 4) (g.moveTo(at, 0), g.lineTo(at + size, size))
    else if (pattern === 5) {
      for (let k = 0; k < 4; k++) {
        g.moveTo(at + size / 14, (k + 0.5) * step)
        g.arc(at, (k + 0.5) * step, size / 14, 0, 7)
      }
    }
  }
  if (pattern === 5) g.fill()
  else g.stroke()
}

/** Zeichnet eine oder mehrere Darstellungen gemeinsam in ein Quadrat, mehrere als Kreisteile. */
export function paint(canvas: HTMLCanvasElement, styles: Style[], dark: boolean) {
  const g = canvas.getContext('2d')
  if (!g) return
  const size = canvas.width
  g.clearRect(0, 0, size, size)
  styles.forEach((s, i) => {
    const [l, c, line] = (tones[s.t] ?? tones[0])[dark ? 'dark' : 'light']
    g.save()
    if (styles.length > 1) {
      const from = (i / styles.length - 0.25) * 2 * Math.PI
      g.beginPath()
      g.moveTo(size / 2, size / 2)
      g.arc(size / 2, size / 2, size, from, from + (2 * Math.PI) / styles.length)
      g.clip()
    }
    g.fillStyle = oklch(l, c, s.h)
    g.fillRect(0, 0, size, size)
    if (s.m) paintPattern(g, size, s.m, line)
    g.restore()
  })
}

const pictures = new Map<string, string>()

/** Dasselbe als Bildadresse für einen Punkt im Netz. */
export function picture(styles: Style[], dark: boolean): string {
  const key = String(dark) + styles.map((s) => `${s.h}-${s.t}-${s.m}`).join()
  let url = pictures.get(key)
  if (!url) {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 64
    paint(canvas, styles, dark)
    url = canvas.toDataURL()
    pictures.set(key, url)
  }
  return url
}
