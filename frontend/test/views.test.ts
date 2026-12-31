import assert from 'node:assert/strict'
import test from 'node:test'
import { steps } from '../src/views.ts'

test('Ladezeit nach Arbeitsschritten', () => {
  assert.deepEqual(steps({ startTime: 0, requestStart: 10, responseStart: 30, responseEnd: 35, loadEventStart: 119, loadEventEnd: 120 }), {
    connect: 10,
    server: 20,
    transfer: 5,
    build: 85,
    total: 120,
  })
})

test('eine vorab geholte Seite hat keine negativen Zeiten', () => {
  const s = steps({ startTime: 0, requestStart: -300, responseStart: -250, responseEnd: -240, loadEventStart: 0, loadEventEnd: 40 })
  assert.deepEqual(s, { connect: 0, server: 0, transfer: 0, build: 40, total: 40 })
})
