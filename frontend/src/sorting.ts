export type Kind = 'zahl' | 'datum' | 'text'

const numberPattern = /^[-+−]?(?:\d{1,3}(?:[.\s\u00a0\u202f]\d{3})+|\d+)(?:,\d+)?$|^[-+−]?\d+\.\d+$/
const datePattern = /^(?:(\d{1,2})\.\s?(\d{1,2})\.\s?)?(\d{1,4})$/

/** Liest Zahlen in deutscher Schreibweise, auch mit Einheit dahinter. */
export function toNumber(text: string): number | null {
  const value = text.trim().replace(/\s?(?:%|€|\$|km|m|cm|mm|kg|g|°)$/, '')
  if (!numberPattern.test(value)) return null
  const plain = value.replace('−', '-').replace(/[\s\u00a0\u202f]/g, '')
  // 3.14 ist eine Kommazahl, 1.234 dagegen tausendzweihundert.
  if (/^[-+]?\d+\.\d+$/.test(plain) && !/^[-+]?\d{1,3}(?:\.\d{3})+$/.test(plain)) return Number(plain)
  return Number(plain.replace(/\./g, '').replace(',', '.'))
}

/** Liest 27.12.1571 und 1571-12-27 als vergleichbare Zahl. */
export function toDate(text: string): number | null {
  const t = text.trim()
  const iso = /^(\d{4})-(\d{2})-(\d{2})$/.exec(t)
  if (iso) return Number(iso[1]) * 10000 + Number(iso[2]) * 100 + Number(iso[3])
  const m = datePattern.exec(t)
  if (!m) return null
  return Number(m[3]) * 10000 + Number(m[2] ?? 0) * 100 + Number(m[1] ?? 0)
}

/** Eine Spalte zählt als Zahl oder Datum, wenn alle gefüllten Zellen passen. */
export function kindOf(values: string[]): Kind {
  const filled = values.filter((v) => v.trim() !== '')
  if (filled.length === 0) return 'text'
  if (filled.every((v) => toNumber(v) !== null)) return 'zahl'
  if (filled.every((v) => toDate(v) !== null)) return 'datum'
  return 'text'
}

const collator = new Intl.Collator('de', { numeric: true })

/** Leere Zellen stehen immer am Ende, egal in welcher Richtung sortiert wird. */
export function compare(a: string, b: string, kind: Kind, down: boolean): number {
  const emptyA = a.trim() === ''
  const emptyB = b.trim() === ''
  if (emptyA || emptyB) return Number(emptyA) - Number(emptyB)
  const read = kind === 'zahl' ? toNumber : toDate
  const order = kind === 'text' ? collator.compare(a, b) : (read(a) ?? 0) - (read(b) ?? 0)
  return down ? -order : order
}
