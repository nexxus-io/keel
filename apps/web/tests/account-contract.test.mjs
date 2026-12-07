import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseAccountPage } from '../src/features/accounts/contract.ts'

test('old account list responses are read-only and invalid capability data fails closed', () => {
  const user = { id: 'id', login: 'operator', display_name: '', email: '', phone: '', enabled: true, super_admin: false, must_change_password: false, version: 1, profile_version: 1 }
  const old = { accounts: [user], next_after: '' }
  assert.equal(parseAccountPage(old).can_create, false)
  assert.equal(parseAccountPage(old).accounts[0].can_update, false)
  assert.equal(parseAccountPage(old).accounts[0].can_change_status, false)
  assert.equal(parseAccountPage(old).accounts[0].can_reset_password, false)
  assert.equal(parseAccountPage(old).accounts[0].can_assign_roles, false)
  assert.equal(parseAccountPage(old).accounts[0].may_manage_membership, false)
  const capable = parseAccountPage({ ...old, accounts: [{ ...user, can_update: true, can_change_status: true, can_reset_password: false }] }).accounts[0]
  assert.equal(capable.can_update, true)
  assert.equal(capable.can_change_status, true)
  assert.equal(capable.can_reset_password, false)
  assert.equal(parseAccountPage({ ...old, can_create: true }).can_create, true)
  assert.equal(parseAccountPage({ ...old, can_create: false }).can_create, false)
  assert.throws(() => parseAccountPage({ ...old, can_create: 'true' }))
  assert.throws(() => parseAccountPage({ ...old, accounts: [{ ...user, enabled: 'true' }] }))
  assert.throws(() => parseAccountPage({ ...old, accounts: [{ ...user, can_update: 'true' }] }))
  assert.throws(() => parseAccountPage({ ...old, accounts: [{ ...user, can_assign_roles: 'true' }] }))
  assert.throws(() => parseAccountPage({ ...old, accounts: [{ ...user, may_manage_membership: 'true' }] }))
  assert.equal(parseAccountPage({ ...old, accounts: [{ ...user, may_manage_membership: true }] }).accounts[0].may_manage_membership, true)
})
