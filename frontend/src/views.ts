/**
 * Meldet dem Wiki, dass eine Seite geladen und zu sehen ist, und wie lange das
 * gedauert hat. Übertragen werden nur der Pfad ohne Suchbegriffe und vier Zeiten.
 */
export function reportView() {
  const send = () => {
    const [entry] = performance.getEntriesByType('navigation') as PerformanceNavigationTiming[]
    const load = entry && entry.type !== 'back_forward' ? steps(entry) : {}
    const body = JSON.stringify({ path: decodePath(location.pathname), ...load })
    navigator.sendBeacon('/-/api/aufruf', body)
  }
  const whenLoaded = () => setTimeout(send, 0) // erst danach steht das Ende des Ladens fest
  const whenVisible = () => {
    if (document.readyState === 'complete') whenLoaded()
    else addEventListener('load', whenLoaded, { once: true })
  }
  if (document.visibilityState === 'visible') whenVisible()
  else document.addEventListener('visibilitychange', whenVisible, { once: true })
}

function decodePath(path: string) {
  try {
    return decodeURIComponent(path)
  } catch {
    return path
  }
}

type Entry = Pick<PerformanceNavigationTiming, 'startTime' | 'requestStart' | 'responseStart' | 'responseEnd' | 'loadEventEnd' | 'loadEventStart'>

/** Teilt die Ladezeit in Verbindung, Server, Übertragung und Aufbau im Browser. */
export function steps(e: Entry) {
  const end = e.loadEventEnd || e.loadEventStart
  // Hat der Browser die Seite vorab geholt, liegen diese Zeiten vor dem Klick.
  const at = (time: number) => Math.min(Math.max(time, e.startTime), end)
  const between = (from: number, to: number) => Math.max(0, Math.round(at(to) - at(from)))
  return {
    connect: between(e.startTime, e.requestStart),
    server: between(e.requestStart, e.responseStart),
    transfer: between(e.responseStart, e.responseEnd),
    build: between(e.responseEnd, end),
    total: Math.round(end - e.startTime),
  }
}
