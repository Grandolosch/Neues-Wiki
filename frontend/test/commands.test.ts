import assert from 'node:assert/strict'
import { test } from 'node:test'
import { EditorState, type TransactionSpec } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import * as edit from '../src/editor/commands.ts'
import { fileRef, linkTarget, pageRef, suggestName } from '../src/editor/refs.ts'

/** Im Text stehen « und » für die Auswahl, ¦ für die Schreibmarke. */
function run(text: string, command: (view: EditorView) => unknown): string {
  const anchor = text.search(/[«¦]/)
  const plain = text.replace(/[«¦]/, '')
  const head = plain.includes('»') ? plain.indexOf('»') : anchor
  let state = EditorState.create({ doc: plain.replace('»', ''), selection: { anchor, head } })
  const view = {
    get state() {
      return state
    },
    dispatch: (spec: TransactionSpec) => (state = state.update(spec).state),
    focus: () => {},
  } as unknown as EditorView
  command(view)
  const { from, to } = state.selection.main
  const doc = state.doc.toString()
  return from === to ? doc.slice(0, from) + '¦' + doc.slice(from) : doc.slice(0, from) + '«' + doc.slice(from, to) + '»' + doc.slice(to)
}

const bold = (v: EditorView) => edit.wrap(v, '**', 'fett')
const italic = (v: EditorView) => edit.wrap(v, '*', 'kursiv')

test('Hervorheben an und aus', () => {
  assert.equal(run('ein «Wort» hier', bold), 'ein **«Wort»** hier')
  assert.equal(run('ein **«Wort»** hier', bold), 'ein «Wort» hier')
  assert.equal(run('ein «**Wort**» hier', bold), 'ein «Wort» hier')
  assert.equal(run('ein Wo¦rt hier', bold), 'ein **«Wort»** hier')
  assert.equal(run('ein **«Wort»** hier', italic), 'ein ***«Wort»*** hier')
  assert.equal(run('ein ***«Wort»*** hier', italic), 'ein **«Wort»** hier')
  assert.equal(run('ein ***«Wort»*** hier', bold), 'ein *«Wort»* hier')
  assert.equal(run('a ¦ b', bold), 'a **«fett»** b')
  assert.equal(run('- «eins\n- zwei»', bold), '- **«eins**\n- **zwei»**')
  assert.equal(run('- **«eins**\n- **zwei»**', bold), '- «eins\n- zwei»')
})

test('Zeilen umwandeln', () => {
  assert.equal(run('«eins\n\nzwei»', (v) => edit.setLines(v, 'nummern')), '1. «eins\n\n2. zwei»')
  assert.equal(run('1. «eins\n2. zwei»', (v) => edit.setLines(v, 'nummern')), '«eins\nzwei»')
  assert.equal(run('- «eins»', (v) => edit.setLines(v, 'aufgaben')), '- [ ] «eins»')
  assert.equal(run('¦', (v) => edit.setLines(v, 'punkte')), '- ¦')
  assert.equal(run('## Ti¦tel', (v) => edit.setLines(v, 3)), '### Ti¦tel')
  assert.equal(run('## Ti¦tel', (v) => edit.setLines(v, 2)), 'Ti¦tel')
  assert.equal(run('Te¦xt', (v) => edit.setLines(v, 'zitat')), '> Te¦xt')
})

test('Blöcke stehen für sich', () => {
  const info = (v: EditorView) => edit.block(v, ':::info', ':::', 'Text')
  assert.equal(run('¦', info), ':::info\n«Text»\n:::')
  assert.equal(run('Ab¦satz\nweiter', info), 'Absatz\n\n:::info\n«Text»\n:::\n\nweiter')
  assert.equal(run('Vor\nei«ns\nzw»ei\nNach', info), 'Vor\n\n:::info\neins\nzwei¦\n:::\n\nNach')
  assert.equal(run('«a\n\nb»', (v) => edit.block(v, '> [!TIPP]', '', 'x', '> ')), '> [!TIPP]\n> a\n>\n> b¦')
})

test('Links, Fußnoten und Verweise', () => {
  assert.equal(run('zu «Seite»', edit.link), 'zu [Seite](«https://»)')
  assert.equal(run('«https://example.org»', edit.link), '[«Linktext»](https://example.org)')
  assert.equal(run('Text¦ hier', edit.footnote), 'Text[^1] hier\n\n[^1]: «Text der Fußnote»\n')
  assert.equal(run('Text[^1] hier¦\n\n[^1]: a\n', edit.footnote), 'Text[^1] hier[^2]\n\n[^1]: a\n[^2]: «Text der Fußnote»\n')
  assert.equal(run('Text\n\n¦', edit.footnote), 'Text\n\n[^1]\n\n[^1]: «Text der Fußnote»\n')
  assert.equal(run('|a|b|\n|-|-|\n|¦|x|', (v) => edit.insertText(v, '![a|30](b.png)')), '|a|b|\n|-|-|\n|![a\\|30](b.png)¦|x|')
})

test('Tabellen im Text', () => {
  assert.equal(run('Text¦', edit.table).split('\n').slice(0, 3).join('\n'), 'Text\n\n| «Spalte 1» | Spalte 2 | Spalte 3 |')
  assert.equal(run('v\n\n|a|b|\n|-|-|\n|1|¦2|\n', (v) => edit.nextCell(v, 1)), 'v\n\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n| ¦    |     |\n')
  assert.equal(run('|a|b|\n|-|-|\n|¦1|2|', (v) => edit.nextCell(v, -1)), '| a   | «b»   |\n| --- | --- |\n| 1   | 2   |')
  assert.equal(run('kein | Strich¦', (v) => edit.nextCell(v, 1)), 'kein | Strich¦')
})

test('Verweise schreiben', () => {
  assert.equal(linkTarget('a b.png'), '<a b.png>')
  assert.equal(fileRef('Karte [1].png', 'bild', 'bild', 300), '![Karte 1|300](<Karte [1].png>)')
  assert.equal(fileRef('a.csv', 'tabelle', 'einbetten'), '{{DataTable datei="a.csv" zeilen=20}}')
  assert.equal(pageRef('A/B', 'Text', true), '[[Text|A/B]]')
  assert.equal(pageRef('A/B', 'Text', false), '[[A/B|Text]]')
  assert.equal(pageRef('A', ' ', false), '[[A]]')
  assert.equal(suggestName('image.png', new Date(2026, 11, 31, 9, 5, 7)), 'Bild 2026-12-31 09.05.07.png')
})
