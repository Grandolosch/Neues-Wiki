import { autocompletion, type CompletionContext } from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap, indentLess, indentMore, redoDepth, undoDepth } from '@codemirror/commands'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { openSearchPanel, search, searchKeymap } from '@codemirror/search'
import { EditorState, Prec } from '@codemirror/state'
import { Decoration, drawSelection, EditorView, highlightActiveLine, highlightActiveLineGutter, keymap, lineNumbers, MatchDecorator, panels, ViewPlugin, type DecorationSet, type ViewUpdate } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'
import { useEffect, useImperativeHandle, useRef, type Ref, type RefObject } from 'react'
import { findPages } from './api'
import * as edit from './commands'

export interface Status {
  undo: boolean
  redo: boolean
  table: boolean
}

/** Was der Rest des Editors mit dem Schreibfeld tun kann. */
export interface Writer {
  view: () => EditorView | null
  cursor: () => number
  selected: () => string
  insert: (text: string) => void
  search: (replace?: boolean) => void
  focus: () => void
  show: (scroll: number) => void
}

interface Props {
  ref: Ref<Writer>
  text: string
  cursor: number
  nonce: string
  /** Hier erscheint die Suche. */
  tools: RefObject<HTMLDivElement | null>
  onText: (text: string) => void
  onStatus: (status: Status) => void
  onFiles: ((files: File[]) => void) | undefined
}

const colors = HighlightStyle.define([
  { tag: t.heading, color: 'var(--schreib-zeichen)' },
  { tag: t.strong, fontWeight: '700' },
  { tag: t.emphasis, fontStyle: 'italic' },
  { tag: t.strikethrough, textDecoration: 'line-through' },
  { tag: [t.link, t.url], color: 'var(--link)' },
  { tag: t.monospace, color: 'var(--schreib-code)' },
  { tag: t.quote, color: 'var(--text-leise)' },
  { tag: [t.processingInstruction, t.contentSeparator, t.labelName, t.comment, t.angleBracket, t.tagName, t.attributeName], color: 'var(--schreib-zeichen)' },
])

const look = EditorView.theme({
  '&': { backgroundColor: 'var(--schreib-flaeche)', color: 'var(--schreib-text)', fontSize: '14px' },
  '&.cm-focused': { outline: '0' },
  '.cm-scroller': { fontFamily: 'var(--schrift-code)', lineHeight: '1.4' },
  '.cm-content': { minHeight: '50vh', padding: '4px 0', caretColor: 'currentColor' },
  '.cm-line': { padding: '0 6px' },
  '.cm-gutters': { borderRight: '1px solid var(--linie)', backgroundColor: 'transparent', color: 'var(--schreib-nummer)' },
  '.cm-activeLine': { backgroundColor: 'var(--schreib-zeile)' },
  '.cm-activeLineGutter': { backgroundColor: 'transparent', color: 'var(--schreib-text)' },
  '.cm-cursor': { borderLeftColor: 'currentColor' },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground': {
    background: 'color-mix(in srgb, var(--link) 28%, transparent)',
  },
  '.cm-seite': { color: 'var(--link)' },
  '.cm-block': { color: 'var(--schreib-code)' },
  '.cm-searchMatch': { backgroundColor: 'color-mix(in srgb, var(--gelb) 35%, transparent)' },
  '.cm-searchMatch-selected': { backgroundColor: 'color-mix(in srgb, var(--gelb) 70%, transparent)' },
  '.cm-tooltip': { border: '1px solid var(--linie)', borderRadius: '6px', backgroundColor: 'var(--flaeche)', color: 'inherit', overflow: 'hidden' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul': { fontFamily: 'inherit', maxHeight: '16rem' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li': { padding: '.3rem .7rem' },
  '.cm-tooltip-autocomplete ul li[aria-selected]': { background: 'var(--flaeche-2)', color: 'var(--link)' },
})

const searchLook = EditorView.theme({
  '&.cm-panels': { backgroundColor: 'transparent', color: 'inherit', borderBottom: '0', width: '100%', position: 'static' },
  '.cm-panel.cm-search': { fontFamily: 'inherit', padding: '8px 32px 6px 8px' },
  '.cm-panel.cm-search label': { fontSize: '.88rem' },
  '.cm-panel.cm-search [name=close]': { fontSize: '1.3rem', color: 'inherit', cursor: 'pointer' },
  '.cm-textfield': { font: 'inherit', fontSize: '.92rem', border: '1px solid var(--linie)', borderRadius: '5px', padding: '.2rem .5rem', backgroundColor: 'var(--flaeche)', color: 'inherit' },
  '.cm-button': { font: 'inherit', fontSize: '.88rem', border: '1px solid var(--linie)', borderRadius: '5px', padding: '.2rem .6rem', background: 'var(--flaeche-2)', color: 'inherit', cursor: 'pointer' },
})

const german = EditorState.phrases.of({
  Find: 'Suchen',
  Replace: 'Ersetzen durch',
  next: 'Weiter',
  previous: 'Zurück',
  all: 'Alle auswählen',
  'match case': 'Groß- und Kleinschreibung',
  regexp: 'Muster',
  'by word': 'Ganze Wörter',
  replace: 'Ersetzen',
  'replace all': 'Alle ersetzen',
  close: 'Schließen',
  'current match': 'aktueller Treffer',
  'replaced $ matches': '$ Treffer ersetzt',
  'replaced match on line $': 'Treffer in Zeile $ ersetzt',
  'on line': 'in Zeile',
  'Go to line': 'Gehe zu Zeile',
  go: 'Los',
  Completions: 'Vorschläge',
})

const matcher = new MatchDecorator({
  regexp: /\[\[[^\]\n]+\]\]|^:::.*$|\{\{[^}\n]*\}\}/g,
  decoration: (m) => Decoration.mark({ class: m[0].startsWith('[[') ? 'cm-seite' : 'cm-block' }),
})
const wikiSyntax = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = matcher.createDeco(view)
    }
    update(u: ViewUpdate) {
      this.decorations = matcher.updateDeco(u, this.decorations)
    }
  },
  { decorations: (v) => v.decorations },
)

/** Nach [[ schlägt das Feld Seiten vor. */
async function suggestPages(context: CompletionContext) {
  const start = context.matchBefore(/\[\[[^[\]|#\n]*/)
  if (!start) return null
  const from = start.from + 2
  const query = context.state.sliceDoc(from, context.pos)
  await new Promise((done) => setTimeout(done, 120))
  if (context.aborted) return null
  const names = await findPages(query).catch(() => [])
  return {
    from,
    filter: false,
    options: names.slice(0, 20).map((name) => ({
      label: name,
      apply: (view: EditorView, _: unknown, at: number, to: number) => {
        const closed = view.state.sliceDoc(to, to + 2) === ']]'
        view.dispatch({ changes: { from: at, to, insert: name + (closed ? '' : ']]') }, selection: { anchor: at + name.length + 2 }, userEvent: 'input.complete' })
      },
    })),
  }
}

/** Öffnet die Suche und stellt die Schreibmarke gleich in das Feld für den neuen Text. */
function openReplace(view: EditorView): boolean {
  openSearchPanel(view)
  view.dom.ownerDocument.querySelector<HTMLInputElement>('.cm-search [name=replace]')?.select()
  return true
}

const inList = (view: EditorView) => /^\s*(?:[-*+]|\d+[.)])\s/.test(view.state.doc.lineAt(view.state.selection.main.head).text)

const keys = Prec.high(
  keymap.of([
    { key: 'Mod-b', run: (v) => edit.wrap(v, '**', 'fetter Text'), preventDefault: true },
    { key: 'Mod-i', run: (v) => edit.wrap(v, '*', 'kursiver Text'), preventDefault: true },
    { key: 'Mod-Shift-s', run: (v) => edit.wrap(v, '~~', 'durchgestrichener Text'), preventDefault: true },
    { key: 'Mod-k', run: edit.link, preventDefault: true },
    { key: 'Mod-j', run: edit.table, preventDefault: true },
    { key: 'Shift-Mod-f', run: openReplace, preventDefault: true },
    // Außerhalb von Tabellen und Listen führt Tab wie gewohnt zum nächsten Feld.
    {
      key: 'Tab',
      run: (v) => edit.nextCell(v, 1) || (inList(v) && indentMore(v)),
      shift: (v) => edit.nextCell(v, -1) || (inList(v) && indentLess(v)),
    },
  ]),
)

export function Field({ ref, text, cursor, nonce, tools, onText, onStatus, onFiles }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const files = useRef(onFiles)
  files.current = onFiles

  useEffect(() => {
    let last = ''
    const status = (state: EditorState) => {
      const next = { undo: undoDepth(state) > 0, redo: redoDepth(state) > 0, table: edit.inTable(state) }
      const key = JSON.stringify(next)
      if (key !== last) onStatus(next)
      last = key
    }
    const take = (list: FileList | undefined, e: Event) => {
      if (!list?.length || !files.current) return false
      e.preventDefault()
      files.current([...list])
      return true
    }
    const v = new EditorView({
      parent: box.current!,
      state: EditorState.create({
        doc: text,
        selection: { anchor: Math.min(cursor, text.replace(/\r\n?/g, '\n').length) },
        extensions: [
          EditorView.cspNonce.of(nonce),
          german,
          look,
          searchLook,
          keys,
          history(),
          drawSelection(),
          EditorView.lineWrapping,
          lineNumbers(),
          highlightActiveLine(),
          highlightActiveLineGutter(),
          EditorState.tabSize.of(4),
          markdown({ base: markdownLanguage, completeHTMLTags: false }),
          syntaxHighlighting(colors),
          wikiSyntax,
          autocompletion({ override: [suggestPages], icons: false }),
          search({ top: true }),
          panels({ topContainer: tools.current! }),
          keymap.of([...searchKeymap, ...historyKeymap, ...defaultKeymap]),
          EditorView.contentAttributes.of({ 'aria-label': 'Text der Seite', spellcheck: 'true', lang: 'de', autocapitalize: 'sentences' }),
          // Oben liegen die Kopfzeile und die Suche über dem Text.
          EditorView.scrollMargins.of(() => ({ top: (tools.current?.offsetHeight ?? 0) + 70, bottom: 30 })),
          EditorView.domEventHandlers({
            // Aus Textprogrammen kommt neben dem Text oft auch ein Bild davon.
            paste: (e) => !e.clipboardData?.types.includes('text/plain') && take(e.clipboardData?.files, e),
            drop: (e, target) => {
              const pos = target.posAtCoords({ x: e.clientX, y: e.clientY })
              if (!take(e.dataTransfer?.files, e)) return false
              if (pos !== null) target.dispatch({ selection: { anchor: pos } })
              return true
            },
          }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) onText(u.state.doc.toString())
            if (u.docChanged || u.selectionSet) status(u.state)
          }),
        ],
      }),
    })
    view.current = v
    status(v.state)
    v.focus()
    if (cursor) v.dispatch({ effects: EditorView.scrollIntoView(v.state.selection.main, { y: 'center' }) })
    return () => v.destroy()
  }, [])

  useImperativeHandle(ref, () => ({
    view: () => view.current,
    cursor: () => view.current?.state.selection.main.head ?? 0,
    selected: () => {
      const s = view.current?.state
      return s ? s.sliceDoc(s.selection.main.from, s.selection.main.to) : ''
    },
    insert: (value) => {
      if (view.current) edit.insertText(view.current, value)
    },
    search: (replace) => {
      if (view.current) (replace ? openReplace : openSearchPanel)(view.current)
    },
    focus: () => view.current?.focus(),
    show: (scroll) => {
      const v = view.current
      if (!v) return
      v.requestMeasure()
      v.contentDOM.focus({ preventScroll: true })
      window.scrollTo(0, scroll)
      requestAnimationFrame(() => window.scrollTo(0, scroll))
    },
  }))

  return <div ref={box} />
}
