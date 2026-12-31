import assert from 'node:assert/strict'
import { test } from 'node:test'
import { cellAt, cellRange, change, findTable, readTable, splitRow, writeTable, type Action } from '../src/editor/table.ts'
import { compare, kindOf, toDate, toNumber } from '../src/sorting.ts'

test('Zeilen teilen', () => {
  assert.deepEqual(splitRow('| a | b\\|c | |'), ['a', 'b\\|c', ''])
  assert.deepEqual(splitRow('a|b'), ['a', 'b'])
  assert.deepEqual(splitRow('| [[A\\|b]] |'), ['[[A\\|b]]'])
})

test('Tabelle finden und ordnen', () => {
  const lines = ['Text', '', 'a|b', '-|:-:', 'länger|x', '1', 'Ende | nicht']
  assert.deepEqual(findTable(lines, 4), { from: 2, to: 4 })
  assert.equal(findTable(lines, 0), null)
  assert.equal(findTable(lines, 6), null)
  assert.deepEqual(writeTable(readTable(lines.slice(2, 5))), ['| a      |  b  |', '| ------ | :-: |', '| länger |  x  |'])
})

test('Zellen unter der Schreibmarke', () => {
  const line = '| a\\|b |  c  |     |'
  assert.equal(cellAt(line, 0), 0)
  assert.equal(cellAt(line, 5), 0)
  assert.equal(cellAt(line, 10), 1)
  assert.equal(cellAt(line, line.length), 2)
  assert.equal(line.slice(cellRange(line, 0).from, cellRange(line, 0).to), 'a\\|b')
  assert.equal(line.slice(cellRange(line, 1).from, cellRange(line, 1).to), 'c')
  assert.deepEqual(cellRange(line, 2), { from: 15, to: 15 })
})

test('Zeilen und Spalten ändern', () => {
  const table = readTable(['|a|b|', '|-|-:|', '|1|2|', '|3|4|'])
  const run = (row: number, column: number, action: Action) => {
    const r = change(table, { row, column }, action)
    return [r.table.rows.map((x) => x.join()).join(' '), r.table.align.join(), r.cell.row, r.cell.column]
  }
  assert.deepEqual(run(0, 0, 'zeile-davor'), ['a,b , 1,2 3,4', ',rechts', 1, 0])
  assert.deepEqual(run(0, 0, 'zeile-danach'), ['a,b , 1,2 3,4', ',rechts', 1, 0])
  assert.deepEqual(run(2, 1, 'zeile-weg'), ['a,b 1,2', ',rechts', 1, 1])
  assert.deepEqual(run(0, 0, 'zeile-weg'), ['a,b 1,2 3,4', ',rechts', 0, 0])
  assert.deepEqual(run(2, 0, 'zeile-hoch'), ['a,b 3,4 1,2', ',rechts', 1, 0])
  assert.deepEqual(run(1, 0, 'zeile-hoch'), ['a,b 1,2 3,4', ',rechts', 1, 0])
  assert.deepEqual(run(1, 0, 'spalte-danach'), ['a,,b 1,,2 3,,4', ',,rechts', 1, 1])
  assert.deepEqual(run(1, 1, 'spalte-weg'), ['a 1 3', '', 1, 0])
  assert.deepEqual(run(1, 1, 'spalte-links'), ['b,a 2,1 4,3', 'rechts,', 1, 0])
  assert.deepEqual(run(1, 1, 'spalte-rechts'), ['a,b 1,2 3,4', ',rechts', 1, 1])
  assert.deepEqual(run(1, 0, 'mitte'), ['a,b 1,2 3,4', 'mitte,rechts', 1, 0])
  assert.deepEqual(run(1, 1, 'rechts'), ['a,b 1,2 3,4', ',', 1, 1])
})

test('Sortieren wie im Deutschen', () => {
  assert.equal(toNumber('1.234,5 km'), 1234.5)
  assert.equal(toNumber('3.14'), 3.14)
  assert.equal(toNumber('−7 %'), -7)
  assert.equal(toNumber('27.12.1571'), null)
  assert.equal(toDate('27.12.1571'), 15711227)
  assert.equal(toDate('1571-12-27'), 15711227)
  assert.equal(kindOf(['1', '', '2,5']), 'zahl')
  assert.equal(kindOf(['27.12.1571', '1600']), 'datum')
  assert.equal(kindOf(['1', 'x']), 'text')
  const words = ['Zoo', '', 'Ärger', 'arm', 'Bild 10', 'Bild 9']
  assert.deepEqual([...words].sort((a, b) => compare(a, b, 'text', false)), ['Ärger', 'arm', 'Bild 9', 'Bild 10', 'Zoo', ''])
  assert.deepEqual([...words].sort((a, b) => compare(a, b, 'text', true)).at(-1), '')
})
