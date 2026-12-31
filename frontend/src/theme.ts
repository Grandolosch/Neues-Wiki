const root = document.documentElement
const system = matchMedia('(prefers-color-scheme: dark)')

export const isDark = () => (root.dataset.design ? root.dataset.design === 'dunkel' : system.matches)

/** Ruft an, sobald sich zwischen hell und dunkel etwas ändert. */
export function onThemeChange(call: () => void): () => void {
  const watcher = new MutationObserver(call)
  watcher.observe(root, { attributes: true, attributeFilter: ['data-design'] })
  system.addEventListener('change', call)
  return () => {
    watcher.disconnect()
    system.removeEventListener('change', call)
  }
}
