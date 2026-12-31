import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addValue, headOf, rowsOf, writeHead } from '../src/editor/head.ts'

test('Angaben schreiben', () => {
  assert.equal(writeHead([]), '')
  assert.equal(writeHead([{ name: 'Ort', values: [] }]), '')
  assert.equal(
    writeHead([
      { name: 'Ort', values: ['Hven', 'Weil der Stadt'] },
      { name: 'Beruf', values: ['Maler, Dichter'] },
      { name: '- x', values: ['true', 'a: b', 'Haus #3', '"', '1571'] },
    ]),
    '---\nOrt: [Hven, Weil der Stadt]\nBeruf: "Maler, Dichter"\n"- x": ["true", "a: b", "Haus \\x233", "\\"", 1571]\n---\n',
  )
})

test('unveränderte Angaben bleiben, wie sie waren', () => {
  const original = { head: '---\nOrt:   Rom\n---\n', props: [{ name: 'Ort', values: ['Rom'] }] }
  assert.equal(headOf(original, rowsOf(original.props, ['ort', 'Beruf'])), original.head)
  assert.equal(headOf(original, [{ name: 'Ort', values: ['Rom', 'Pisa'] }]), '---\nOrt: [Rom, Pisa]\n---\n')
  assert.equal(headOf(original, [{ name: 'Ort', values: [] }]), '')
})

test('Werte aufnehmen', () => {
  assert.deepEqual(addValue(['Rom'], '  rom '), ['Rom'])
  assert.deepEqual(addValue(['Rom'], ' Neu  York '), ['Rom', 'Neu York'])
  assert.deepEqual(addValue(['Rom'], 'Unbelegt'), [])
})
