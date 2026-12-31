/** Tabellen in Markdown lesen, ändern und ordentlich ausgerichtet schreiben. */

export type Align = 'links' | 'mitte' | 'rechts' | ''

export interface Table {
  rows: string[][] // die erste ist die Kopfzeile
  align: Align[]
}

/** Teilt eine Zeile an den senkrechten Strichen, außer an \| */
export function splitRow(line: string): string[] {
  let text = line.trim()
  if (text.startsWith('|')) text = text.slice(1)
  const cells: string[] = []
  let cell = ''
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!
    if (c === '\\' && i + 1 < text.length) {
      cell += c + text[++i]!
    } else if (c === '|') {
      cells.push(cell.trim())
      cell = ''
      if (i === text.length - 1) return cells
    } else {
      cell += c
    }
  }
  cells.push(cell.trim())
  return cells
}

const isRow = (line: string | undefined) => line !== undefined && line.trim() !== '' && /(^|[^\\])\|/.test(line)
const isRule = (line: string | undefined) => isRow(line) && splitRow(line!).every((c) => /^:?-+:?$/.test(c))

/** Sucht die Tabelle, zu der eine Zeile gehört. to ist die letzte Zeile. */
export function findTable(lines: string[], at: number): { from: number; to: number } | null {
  if (!isRow(lines[at])) return null
  let from = at
  let to = at
  while (isRow(lines[from - 1])) from--
  while (isRow(lines[to + 1])) to++
  return isRule(lines[from + 1]) ? { from, to } : null
}

export function readTable(lines: string[]): Table {
  const align = splitRow(lines[1] ?? '').map((c): Align => {
    const left = c.startsWith(':')
    const right = c.endsWith(':')
    return left && right ? 'mitte' : right ? 'rechts' : left ? 'links' : ''
  })
  const rows = lines.filter((_, i) => i !== 1).map(splitRow)
  const width = Math.max(align.length, ...rows.map((r) => r.length))
  while (align.length < width) align.push('')
  for (const r of rows) while (r.length < width) r.push('')
  return { rows, align }
}

const length = (s: string) => [...s].length

export function writeTable({ rows, align }: Table): string[] {
  const widths = align.map((_, c) => Math.max(3, ...rows.map((r) => length(r[c] ?? ''))))
  const pad = (s: string, c: number) => {
    const space = widths[c]! - length(s)
    if (align[c] === 'rechts') return ' '.repeat(space) + s
    if (align[c] === 'mitte') return ' '.repeat(Math.floor(space / 2)) + s + ' '.repeat(Math.ceil(space / 2))
    return s + ' '.repeat(space)
  }
  const line = (cells: string[]) => '| ' + cells.join(' | ') + ' |'
  const rule = widths.map((w, c) => {
    const a = align[c]
    return (a === 'links' || a === 'mitte' ? ':' : '-') + '-'.repeat(w - 2) + (a === 'rechts' || a === 'mitte' ? ':' : '-')
  })
  const [head, ...body] = rows.map((r) => line(r.map(pad)))
  return [head!, line(rule), ...body]
}

/** Zelle, in der die Schreibmarke steht. */
export interface Cell {
  row: number
  column: number
}

export function cellAt(line: string, offset: number): number {
  const before = line.slice(0, offset).trimStart()
  let count = 0
  for (let i = 0; i < before.length; i++) {
    if (before[i] === '\\') i++
    else if (before[i] === '|') count++
  }
  const cell = line.trimStart().startsWith('|') ? count - 1 : count
  return Math.min(Math.max(cell, 0), splitRow(line).length - 1)
}

/** Beginn und Ende des Inhalts einer Zelle in einer fertig geschriebenen Zeile. */
export function cellRange(line: string, column: number): { from: number; to: number } {
  let count = -1
  for (let i = 0; i < line.length; i++) {
    if (line[i] === '\\') i++
    else if (line[i] === '|' && ++count === column) {
      const text = splitRow(line)[column] ?? ''
      let from = i + 1
      while (line[from] === ' ' && from < line.length - 2 && (text !== '' || from === i + 1)) from++
      return { from, to: from + text.length }
    }
  }
  return { from: line.length, to: line.length }
}

export type Action =
  | 'ordnen'
  | 'zeile-davor'
  | 'zeile-danach'
  | 'zeile-weg'
  | 'zeile-hoch'
  | 'zeile-runter'
  | 'spalte-davor'
  | 'spalte-danach'
  | 'spalte-weg'
  | 'spalte-links'
  | 'spalte-rechts'
  | 'links'
  | 'mitte'
  | 'rechts'

/** Führt eine Änderung aus und sagt, wo die Schreibmarke danach steht. */
export function change(table: Table, { row, column }: Cell, action: Action): { table: Table; cell: Cell } {
  const rows = table.rows.map((r) => [...r])
  const align = [...table.align]
  const empty = () => align.map(() => '')
  const last = rows.length - 1
  switch (action) {
    case 'zeile-davor':
      row = Math.max(row, 1) // über der Kopfzeile kann nichts stehen
      rows.splice(row, 0, empty())
      break
    case 'zeile-danach':
      rows.splice(++row, 0, empty())
      break
    case 'zeile-weg':
      if (row > 0) {
        rows.splice(row, 1)
        row = Math.min(row, rows.length - 1)
      }
      break
    case 'zeile-hoch':
    case 'zeile-runter': {
      const to = row + (action === 'zeile-hoch' ? -1 : 1)
      if (row > 0 && to > 0 && to <= last) {
        ;[rows[row], rows[to]] = [rows[to]!, rows[row]!]
        row = to
      }
      break
    }
    case 'spalte-davor':
    case 'spalte-danach':
      if (action === 'spalte-danach') column++
      for (const r of rows) r.splice(column, 0, '')
      align.splice(column, 0, '')
      break
    case 'spalte-weg':
      if (align.length > 1) {
        for (const r of rows) r.splice(column, 1)
        align.splice(column, 1)
        column = Math.min(column, align.length - 1)
      }
      break
    case 'spalte-links':
    case 'spalte-rechts': {
      const to = column + (action === 'spalte-links' ? -1 : 1)
      if (to >= 0 && to < align.length) {
        for (const r of rows) [r[column], r[to]] = [r[to]!, r[column]!]
        ;[align[column], align[to]] = [align[to]!, align[column]!]
        column = to
      }
      break
    }
    case 'links':
    case 'mitte':
    case 'rechts':
      align[column] = align[column] === action ? '' : action
      break
  }
  return { table: { rows, align }, cell: { row, column } }
}
