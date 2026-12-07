import assert from 'node:assert/strict'
import {readFile} from 'node:fs/promises'
import {test} from 'node:test'
import {evaluate, policy} from './preview.mjs'

for (const [date, time, allowed, reason] of [
  ['2026-12-23', '09:00', true, /weekday/],
  ['2026-12-23', '17:00', false, /Outside/],
  ['2026-12-23', '08:59', false, /Outside/],
  ['2026-12-05', '14:00', false, /Weekend/],
  ['2026-12-06', '14:00', false, /Weekend/],
  ['2026-12-24', '14:00', false, /Year-end/],
  ['2027-01-01', '14:00', false, /Year-end/],
]) {
  test(`${date} ${time}`, () => {
    const result = evaluate(new Date(`${date}T00:00:00Z`), time)
    assert.equal(result.allowed, allowed)
    assert.match(result.reason, reason)
    if (result.reason.match(/Year-end/)) assert.ok(policy.includes(`"${date}"`))
  })
}

test('the copied policy matches the Kubernetes sample', async () => {
  const sample = await readFile(new URL('../config/samples/calendargate_v1alpha1_changefreeze.yaml', import.meta.url), 'utf8')
  assert.equal(sample.replaceAll('\r\n', '\n').trimEnd(), policy)
})
