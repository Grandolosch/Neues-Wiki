import { EditorSelection, type ChangeSpec, type EditorState, type SelectionRange } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import { cellAt, cellRange, change, findTable, readTable, writeTable, type Action } from './table.ts'

/** Beginn einer Zeile, der nicht zum Text gehört: Zitat, Liste, Überschrift. */
const lineStart = /^\s*(?:>\s?)*(?:[-*+]\s+(?:\[[ xX]\]\s+)?|\d+[.)]\s+|#{1,6}\s+)?/

function run(text: string, char: string, from: number, step: 1 | -1) {
  let n = 0
  while (text[from + n * step] === char) n++
  return n
}

/** Teilt eine Auswahl in Stücke je Zeile, denn Hervorhebungen enden am Absatz. */
function pieces(state: EditorState, range: SelectionRange) {
  const first = state.doc.lineAt(range.from)
  if (range.to <= first.to) return [{ from: range.from, to: range.to }]
  const out: { from: number; to: number }[] = []
  for (let n = first.number; n <= state.doc.lineAt(range.to).number; n++) {
    const line = state.doc.line(n)
    const from = Math.max(range.from, line.from + (lineStart.exec(line.text)?.[0].length ?? 0))
    const to = Math.min(range.to, line.from + line.text.trimEnd().length)
    if (to > from) out.push({ from, to })
  }
  return out
}

/** Setzt Zeichen wie ** um die Auswahl oder nimmt sie wieder weg. */
export function wrap(view: EditorView, mark: string, sample: string): boolean {
  const { state } = view
  const char = mark[0]!
  const active = (n: number) => (mark === '*' ? n % 2 === 1 : n >= mark.length)
  const update = state.changeByRange((range) => {
    if (range.empty) range = state.wordAt(range.head) ?? range
    if (range.empty) {
      return { changes: { from: range.head, insert: mark + sample + mark }, range: EditorSelection.range(range.head + mark.length, range.head + mark.length + sample.length) }
    }
    const spots = pieces(state, range)
    // Stehen die Zeichen mit in der Auswahl, zählt nur, was dazwischen steht.
    for (const s of spots) {
      const text = state.sliceDoc(s.from, s.to)
      const lead = run(text, char, 0, 1)
      const trail = run(text, char, text.length - 1, -1)
      if (lead < text.length && !text.slice(lead, text.length - trail).includes(char)) {
        s.from += lead
        s.to -= trail
      }
    }
    const marked = spots.map(({ from, to }) => {
      const line = state.doc.lineAt(from)
      return active(Math.min(run(line.text, char, from - line.from - 1, -1), run(line.text, char, to - line.from, 1)))
    })
    const off = marked.length > 0 && marked.every(Boolean)
    const changes = spots.flatMap<ChangeSpec>(({ from, to }, i) =>
      off
        ? [{ from: from - mark.length, to: from }, { from: to, to: to + mark.length }]
        : marked[i]
          ? []
          : [{ from, insert: mark }, { from: to, insert: mark }],
    )
    if (!spots.length) return { range }
    const set = state.changes(changes)
    return { changes, range: EditorSelection.range(set.mapPos(spots[0]!.from, 1), set.mapPos(spots.at(-1)!.to, -1)) }
  })
  view.dispatch(state.update(update, { userEvent: 'input', scrollIntoView: true }))
  view.focus()
  return true
}

function selectedLines(state: EditorState) {
  const { from, to } = state.selection.main
  const last = state.doc.lineAt(to).number
  return Array.from({ length: last - state.doc.lineAt(from).number + 1 }, (_, i) => state.doc.line(last - i)).reverse()
}

export type LineKind = 'punkte' | 'nummern' | 'aufgaben' | 'zitat' | 1 | 2 | 3 | 4 | 5 | 6

/** Jeder Druck macht die Überschrift eine Stufe kleiner, nach der letzten ist die Zeile wieder Text. */
export function nextHeading(view: EditorView) {
  const level = /^(#{1,6})\s/.exec(view.state.doc.lineAt(view.state.selection.main.from).text)?.[1]?.length ?? 0
  setLines(view, Math.min(level + 1, 6) as LineKind)
}

/** Macht aus Zeilen eine Liste, ein Zitat oder eine Überschrift und zurück. */
export function setLines(view: EditorView, kind: LineKind) {
  const { state } = view
  const all = selectedLines(state)
  const lines = all.length > 1 ? all.filter((l) => l.text.trim()) : all
  const list = /^(\s*)(?:([-*+])\s+(\[[ xX]\]\s+)?|(\d+)[.)]\s+)?/
  const has = (text: string) => {
    if (kind === 'zitat') return /^\s*>/.test(text)
    if (typeof kind === 'number') return (/^(#{1,6})\s/.exec(text)?.[1]?.length ?? 0) === kind
    const m = list.exec(text)!
    return kind === 'nummern' ? !!m[4] : !!m[2] && !!m[3] === (kind === 'aufgaben')
  }
  const off = lines.every((l) => has(l.text))
  const changes = lines.map((l, i) => {
    if (kind === 'zitat') return off ? { from: l.from, to: l.from + /^\s*>\s?/.exec(l.text)![0].length } : { from: l.from, insert: '> ' }
    if (typeof kind === 'number') {
      return { from: l.from, to: l.from + (/^#{1,6}\s+/.exec(l.text)?.[0].length ?? 0), insert: off ? '' : '#'.repeat(kind) + ' ' }
    }
    const m = list.exec(l.text)!
    const mark = off ? '' : kind === 'punkte' ? '- ' : kind === 'aufgaben' ? '- [ ] ' : `${i + 1}. `
    return { from: l.from + m[1]!.length, to: l.from + m[0].length, insert: mark }
  })
  const set = state.changes(changes)
  view.dispatch({ changes: set, selection: state.selection.map(set, 1), userEvent: 'input', scrollIntoView: true })
  view.focus()
}

/** Setzt einen Block auf eigene Zeilen. Ausgewählter Text kommt hinein. */
export function block(view: EditorView, open: string, close: string, sample: string, linePrefix = '') {
  const { state } = view
  const { main } = state.selection
  const first = state.doc.lineAt(main.from)
  const last = state.doc.lineAt(main.to)
  const inner = main.empty ? sample : state.sliceDoc(first.from, last.to)
  const body = linePrefix ? inner.split('\n').map((l) => (linePrefix + l).trimEnd()).join('\n') : inner
  // Ohne Auswahl entsteht der Block unter der Zeile mit der Schreibmarke.
  const replace = !main.empty || first.text.trim() === ''
  const from = replace ? first.from : last.to
  const to = last.to
  const above = replace ? first.number > 1 && state.doc.line(first.number - 1).text.trim() !== '' : true
  const below = last.number < state.doc.lines && state.doc.line(last.number + 1).text.trim() !== ''
  const before = (replace ? '' : '\n') + (above ? '\n' : '') + (open ? open + '\n' : '')
  const insert = before + body + (close ? '\n' + close : '') + (below ? '\n' : '')
  const start = from + before.length + linePrefix.length
  view.dispatch({
    changes: { from, to, insert },
    selection: main.empty ? EditorSelection.range(start, from + before.length + body.length) : EditorSelection.cursor(from + before.length + body.length),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
}

/** Fügt Text an der Schreibmarke ein. In Tabellen braucht | einen Schrägstrich. */
export function insertText(view: EditorView, text: string, select?: string) {
  const { state } = view
  const { main } = state.selection
  if (tableAt(state)) text = text.replace(/(^|[^\\])\|/g, '$1\\|').replace(/\n+/g, ' ')
  const at = select ? text.indexOf(select) : -1
  view.dispatch({
    changes: { from: main.from, to: main.to, insert: text },
    selection: at < 0 ? EditorSelection.cursor(main.from + text.length) : EditorSelection.range(main.from + at, main.from + at + select!.length),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
}

export function link(view: EditorView): boolean {
  const { state } = view
  let { main } = state.selection
  if (main.empty) main = state.wordAt(main.head) ?? main
  const text = state.sliceDoc(main.from, main.to).replace(/\n/g, ' ')
  view.dispatch({ selection: main })
  if (/^https?:\/\/\S+$/.test(text)) insertText(view, `[Linktext](${text})`, 'Linktext')
  else insertText(view, `[${text || 'Linktext'}](https://)`, text ? 'https://' : 'Linktext')
  return true
}

/** Setzt die nächste freie Fußnote und springt zu ihrem Text am Ende. */
export function footnote(view: EditorView) {
  const { state } = view
  const doc = state.doc.toString()
  let n = 1
  while (doc.includes(`[^${n}]`)) n++
  const at = state.selection.main.to
  const end = doc.trimEnd().length
  const lastLine = state.doc.lineAt(end).text
  const gap = end === 0 || /^\[\^[^\]]+\]:/.test(lastLine) ? '\n' : '\n\n'
  const sample = 'Text der Fußnote'
  const note = `${gap}[^${n}]: ${sample}\n`
  const mark = `[^${n}]`
  const changes = at <= end ? [{ from: at, insert: mark }, { from: end, to: state.doc.length, insert: note }] : [{ from: at, insert: mark + note }]
  const stop = (at <= end ? end : at) + mark.length + note.length - 1
  view.dispatch({ changes, selection: EditorSelection.range(stop - sample.length, stop), userEvent: 'input', scrollIntoView: true })
  view.focus()
}

function tableAt(state: EditorState) {
  const at = state.doc.lineAt(state.selection.main.head)
  if (!at.text.includes('|')) return null
  // Nur die Umgebung lesen, der Text kann sehr lang sein.
  let first = at.number
  let last = at.number
  while (first > 1 && state.doc.line(first - 1).text.includes('|')) first--
  while (last < state.doc.lines && state.doc.line(last + 1).text.includes('|')) last++
  const lines = Array.from({ length: last - first + 1 }, (_, i) => state.doc.line(first + i).text)
  const found = findTable(lines, at.number - first)
  if (!found) return null
  const line = at.number - first - found.from
  return {
    from: state.doc.line(first + found.from).from,
    to: state.doc.line(first + found.to).to,
    lines: lines.slice(found.from, found.to + 1),
    row: line <= 1 ? 0 : line - 1,
    column: line === 1 ? 0 : cellAt(at.text, state.selection.main.head - at.from),
  }
}

export const inTable = (state: EditorState) => tableAt(state) !== null

function put(view: EditorView, at: { from: number; to: number }, lines: string[], row: number, column: number) {
  const index = row === 0 ? 0 : row + 1
  const start = at.from + lines.slice(0, index).reduce((n, l) => n + l.length + 1, 0)
  const cell = cellRange(lines[index]!, column)
  view.dispatch({
    changes: { from: at.from, to: at.to, insert: lines.join('\n') },
    selection: EditorSelection.range(start + cell.from, start + cell.to),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
}

export function editTable(view: EditorView, action: Action): boolean {
  const at = tableAt(view.state)
  if (!at) return false
  const { table, cell } = change(readTable(at.lines), at, action)
  put(view, at, writeTable(table), cell.row, cell.column)
  return true
}

/** Ordnet die Tabelle unter der Schreibmarke oder legt eine neue an. */
export function table(view: EditorView): boolean {
  if (!editTable(view, 'ordnen')) {
    block(view, '', '', '')
    const { from } = view.state.selection.main
    put(view, { from, to: from }, writeTable({ rows: [['Spalte 1', 'Spalte 2', 'Spalte 3'], ['', '', ''], ['', '', '']], align: ['', '', ''] }), 0, 0)
  }
  return true
}

/** Tab führt zur nächsten Zelle, am Ende entsteht eine neue Zeile. */
export function nextCell(view: EditorView, step: 1 | -1): boolean {
  const at = tableAt(view.state)
  if (!at) return false
  const t = readTable(at.lines)
  let { row, column } = at
  column += step
  if (column >= t.align.length) {
    column = 0
    if (++row >= t.rows.length) t.rows.push(t.align.map(() => ''))
  } else if (column < 0) {
    if (row === 0) return true
    row--
    column = t.align.length - 1
  }
  put(view, at, writeTable(t), row, column)
  return true
}
