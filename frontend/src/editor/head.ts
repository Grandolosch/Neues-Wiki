export interface Property {
  name: string
  values: string[]
}

const plainName = /^\p{L}[\p{L}\p{N}_.()&+-]*(?: [\p{L}\p{N}_.()&+-]+)*$/u
const plainValue = /^[\p{L}\p{N}][\p{L}\p{N}.()'’&+/–-]*(?: [\p{L}\p{N}.()'’&+/–-]+)*$/u
/** Diese Wörter haben in den Angaben eine eigene Bedeutung. */
const reserved = /^(?:null|true|false|yes|no|on|off|y|n)$/i

const quote = (s: string) => JSON.stringify(s).replaceAll('#', '\\x23')
const writeName = (s: string) => (plainName.test(s) && !reserved.test(s) ? s : quote(s))
const writeValue = (s: string) => (plainValue.test(s) && !reserved.test(s) ? s : quote(s))

/** Schreibt die Angaben für den Anfang des Textes. Leere Kategorien entfallen. */
export function writeHead(props: Property[]): string {
  const lines = props.flatMap(({ name, values }) => {
    if (values.length === 0) return []
    const list = values.map(writeValue)
    return [`${writeName(name)}: ${list.length === 1 ? list[0] : `[${list.join(', ')}]`}`]
  })
  return lines.length ? `---\n${lines.join('\n')}\n---\n` : ''
}

export const same = (a: string, b: string) => a.toLocaleLowerCase('de') === b.toLocaleLowerCase('de')

/** Solange niemand etwas ändert, bleiben die Angaben buchstäblich, wie sie waren. */
export function headOf(original: { head: string; props: Property[] }, now: Property[]): string {
  const filled = (list: Property[]) => JSON.stringify(list.filter((p) => p.values.length > 0).map((p) => [p.name, p.values]))
  return filled(original.props) === filled(now) ? original.head : writeHead(now)
}

/** Vorhandene Angaben und alle Kategorien, die diese Seitenart anbietet. */
export function rowsOf(props: Property[], categories: string[]): Property[] {
  return [...props, ...categories.filter((c) => !props.some((p) => same(p.name, c))).map((name) => ({ name, values: [] }))]
}

/** Nimmt einen Wert auf. „unbelegt“ und echte Werte schließen sich aus. */
export function addValue(values: string[], input: string): string[] {
  const value = input.trim().replace(/\s+/g, ' ')
  if (!value) return values
  if (same(value, 'unbelegt')) return []
  return values.some((v) => same(v, value)) ? values : [...values, value]
}
