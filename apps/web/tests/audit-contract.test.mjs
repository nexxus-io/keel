import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseAuditPage } from '../src/features/audit/contract.ts'

test('audit pages preserve large identifiers and reject malformed data', () => {
  const entry = { id: '9007199254740993', actor_id: 'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', action: 'role.update', target_kind: 'role', target_id: 'example', occurred_at: '2026-12-02T00:00:00Z' }
  assert.equal(parseAuditPage({ entries: [entry], next_before: entry.id }).entries[0].id, entry.id)
  for (const page of [
    { entries: [{ ...entry, id: 9007199254740993 }], next_before: '' },
    { entries: [entry, entry], next_before: '' },
    { entries: [entry], next_before: '-1' },
    { entries: [{ ...entry, occurred_at: 'bad' }], next_before: '' },
  ]) assert.throws(() => parseAuditPage(page))
})
