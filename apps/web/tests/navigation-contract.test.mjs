import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseManagement } from '../src/features/navigation/contract.ts'
const leaf = { id: 'users', owner: 'account-admin', title: '用户', icon: '', path: '/system/users', permission: 'user.read', order: 10, hidden: false, using_default: true, version: 0, children: [] }
const group = { ...leaf, id: 'system', title: '系统', path: '', permission: '', children: [leaf] }
test('management catalogue validates hierarchy and rejects malformed or duplicate entries', () => {
  assert.equal(parseManagement({ entries: [group] })[0].children[0].id, 'users')
  for (const value of [null, {}, { entries: [{ ...leaf, version: -1 }] }, { entries: [{ ...leaf, hidden: 'false' }] },
    { entries: [{ ...leaf, path: 'https://example.invalid' }] }, { entries: [leaf, leaf] },
    { entries: [{ ...group, path: '/invalid' }] }, { entries: [{ ...leaf, title: '  ' }] },
    { entries: [{ ...leaf, icon: 'invalid_icon' }] }, { entries: [{ ...leaf, order: 100001 }] }]) assert.throws(() => parseManagement(value))
})
