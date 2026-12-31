import mermaid from 'mermaid'

const root = document.documentElement
const system = matchMedia('(prefers-color-scheme: dark)')
const isDark = () => (root.dataset.design ? root.dataset.design === 'dunkel' : system.matches)

const shown = new Map<HTMLElement, { source: string; pre: HTMLElement }>()
let watching = false

/** Das fertige Diagramm steht als Bild auf der Seite, darin kann nichts ausgeführt werden. */
export function showDiagrams(list: HTMLElement[]) {
  if (!watching) {
    watching = true
    const again = () => void drawAll([...shown.keys()].filter((box) => box.isConnected))
    new MutationObserver(again).observe(root, { attributes: true, attributeFilter: ['data-design'] })
    system.addEventListener('change', again)
  }
  for (const pre of list) {
    const box = document.createElement('div')
    box.className = 'diagrammbild'
    pre.replaceWith(box)
    box.append(pre)
    shown.set(box, { source: pre.textContent ?? '', pre })
  }
  void drawAll(list.map((pre) => pre.parentElement!))
}

async function drawAll(boxes: HTMLElement[]) {
  mermaid.initialize({ startOnLoad: false, theme: isDark() ? 'dark' : 'default', fontFamily: 'system-ui, sans-serif' })
  for (const [i, box] of boxes.entries()) {
    const { source, pre } = shown.get(box)!
    try {
      const { svg, width, height } = await mermaid.render(`d${i}`, source)
      const img = new Image(Math.ceil(width), Math.ceil(height))
      img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg.replace('width="100%"', `width="${width}" height="${height}"`))
      img.alt = 'Diagramm: ' + source.trim()
      box.replaceChildren(img)
    } catch (e) {
      const hint = document.createElement('p')
      hint.className = 'einbettungsfehler'
      hint.textContent = 'Dieses Diagramm ist nicht lesbar. ' + (e instanceof Error ? (e.message.split('\n')[0] ?? '') : '')
      box.replaceChildren(hint, pre)
    }
  }
}
