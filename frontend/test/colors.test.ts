import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { oklch, ramp } from '../src/net/colors.ts'

test('oklch rechnet wie der Browser', () => {
  assert.equal(oklch(1, 0, 0), '#ffffff')
  assert.equal(oklch(0, 0, 0), '#000000')
  assert.equal(oklch(0.627955, 0.257683, 29.234), '#ff0000')
  assert.match(oklch(0.62, 0.14, 200), /^#[0-9a-f]{6}$/)
})

test('Stufen unterscheiden sich', () => {
  for (const dark of [true, false]) assert.equal(new Set(ramp(6, dark)).size, 6)
})

test('Netz und Stylesheet benutzen dieselben Abstufungen', () => {
  const css = readFileSync(new URL('../src/farben.css', import.meta.url), 'utf8')
  const ts = readFileSync(new URL('../src/net/colors.ts', import.meta.url), 'utf8')
  const inCSS = [...css.matchAll(/--(?:hell|dunkel): ([\d.]+) ([\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])])
  const inTS = [...ts.matchAll(/(?:light|dark): \[([\d.]+), ([\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])])
  assert.equal(inCSS.length, 8)
  assert.deepEqual(inCSS, inTS)
})
