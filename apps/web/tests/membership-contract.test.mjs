import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseMembership } from '../src/features/accounts/membership-contract.ts'

const a = '00000000-0000-4000-8000-000000000010'
const b = '00000000-0000-4000-8000-000000000011'
test('membership selections require unique UUIDs and a consistent primary', () => {
  assert.deepEqual(parseMembership({ version: 0, primary: '', organizations: [] }), { version: 0, primary: '', organizations: [] })
  assert.deepEqual(parseMembership({ version: 2, primary: a, organizations: [b, a], changed: true }, true), { version: 2, primary: a, organizations: [a, b], changed: true })
  for (const value of [
    { version: -1, primary: '', organizations: [] },
    { version: 1, primary: '', organizations: [a] },
    { version: 1, primary: b, organizations: [a] },
    { version: 1, primary: a, organizations: [a, a] },
    { version: 1, primary: a, organizations: ['invalid'] },
    { version: 1, primary: a, organizations: [a], changed: 'true' },
  ]) assert.throws(() => parseMembership(value))
  assert.throws(() => parseMembership({ version: 1, primary: a, organizations: [a] }, true))
})
