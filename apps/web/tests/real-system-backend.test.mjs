import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { test } from 'node:test'

// Mutates the configured service: the caller must provide a fresh, disposable
// loopback instance and database. Never use a user's database.
test('system workbench operates with base modules', { skip: !process.env.KEEL_WEB_SYSTEM_TEST_URL }, async () => {
  const base = new URL(process.env.KEEL_WEB_SYSTEM_TEST_URL)
  if (process.env.KEEL_WEB_SYSTEM_DISPOSABLE !== '1' || base.protocol !== 'http:' || base.hostname !== '127.0.0.1' || base.pathname !== '/' || !base.port || base.search || base.hash) throw new Error('explicit disposable loopback test service required')
  const initialPassword = process.env.KEEL_WEB_SYSTEM_INITIAL_PASSWORD
  const newPassword = process.env.KEEL_WEB_SYSTEM_NEW_PASSWORD
  if (!initialPassword || !newPassword || initialPassword === newPassword) throw new Error('distinct test-only administrator passwords required')
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { isSecureContext: true } })
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { locks: { request: (_name, _options, fn) => fn() } } })
  Object.defineProperty(globalThis, 'BroadcastChannel', { configurable: true, value: class { addEventListener() {} postMessage() {} } })
  const nativeFetch = globalThis.fetch
  let cookie = ''
  globalThis.fetch = async (path, options) => {
    const headers = { ...options.headers }
    if (cookie && path.startsWith('/api/v1/auth/')) headers.Cookie = cookie
    const response = await nativeFetch(new URL(path, base), { ...options, headers })
    for (const entry of response.headers.getSetCookie()) {
      if (entry.startsWith('keel_refresh=')) cookie = entry.split(';', 1)[0]
    }
    return response
  }
  const { session } = await import('../packages/browser-session/dist/index.js?real-system-backend')
  await session.initialize()
  assert.equal(session.getSnapshot().status, 'signed-out')
  await session.login('admin', initialPassword)
  assert.equal(session.getSnapshot().account.must_change_password, true)
  const blockedBeforeChange = [
    '/api/v1/accounts?limit=20',
    '/api/v1/authorization/roles?limit=20',
    '/api/v1/organizations?limit=20',
    '/api/v1/navigation',
    '/api/v1/navigation/manage',
    '/api/v1/audit/events?limit=20',
  ]
  for (const path of blockedBeforeChange) {
    assert.equal((await session.authenticated(path)).status, 403, `${path}: initial administrator must change password`)
  }
  const blockedCreate = await session.authorizedWrite('/api/v1/authorization/roles', 'POST', { name: 'blocked-initial-role', permissions: ['user.read'], scope: { kind: 'all', organizations: [], include_descendants: false } })
  assert.equal(blockedCreate.status, 403)
  await session.changePassword(initialPassword, newPassword)
  assert.equal(session.getSnapshot().status, 'signed-out')
  await session.login('admin', newPassword)
  assert.equal(session.getSnapshot().account.must_change_password, false)
  assert.equal((await nativeFetch(new URL('/health/ready', base))).status, 204)
  const nav = await session.authenticated('/api/v1/navigation')
  assert.equal(nav.status, 200)
  const flatten = (entries) => entries.flatMap((entry) => [entry, ...flatten(entry.children ?? [])])
  const paths = flatten((await nav.json()).entries).map((entry) => entry.path)
  for (const path of ['/system/users', '/system/roles', '/system/organizations', '/system/audit']) assert.ok(paths.includes(path), `${path} is missing`)
  const { parseManagement } = await import('../src/features/navigation/contract.ts')
  const menu = await session.authenticated('/api/v1/navigation/manage')
  assert.equal(menu.status, 200)
  assert.ok(flatten(parseManagement(await menu.json())).some((entry) => entry.path === '/system/users'))
  const rolesAfterPasswordChange = await session.authenticated('/api/v1/authorization/roles?limit=20&search=blocked-initial-role')
  assert.equal(rolesAfterPasswordChange.status, 200)
  assert.equal((await rolesAfterPasswordChange.json()).roles.length, 0, 'rejected role creation must not persist')
  const audit = await session.authenticated('/api/v1/audit/events?limit=20')
  assert.equal(audit.status, 200)
  const { parseAuditPage } = await import('../src/features/audit/contract.ts')
  assert.ok(parseAuditPage(await audit.json()).entries.length > 0)
  assert.equal((await session.authenticated('/api/v1/navigation')).status, 200)
  const actorID = session.getSnapshot().account.account_id
  const filter = new URLSearchParams({ limit: '1', actor_id: actorID, action: 'navigation.read' })
  const filtered = await session.authenticated(`/api/v1/audit/events?${filter}`)
  assert.equal(filtered.status, 200)
  const firstAuditPage = parseAuditPage(await filtered.json())
  assert.equal(firstAuditPage.entries.length, 1)
  assert.equal(firstAuditPage.entries[0].actor_id, actorID)
  assert.equal(firstAuditPage.entries[0].action, 'navigation.read')
  assert.ok(firstAuditPage.next_before)
  filter.set('before', firstAuditPage.next_before)
  const following = await session.authenticated(`/api/v1/audit/events?${filter}`)
  assert.equal(following.status, 200)
  const followingPage = parseAuditPage(await following.json())
  assert.equal(followingPage.entries.length, 1)
  assert.ok(BigInt(followingPage.entries[0].id) < BigInt(firstAuditPage.entries[0].id))
  assert.equal(followingPage.entries[0].action, 'navigation.read')
  assert.equal((await session.authenticated('/api/v1/audit/events?actor_id=invalid')).status, 400)
  const { parseUnitPage } = await import('../src/features/organizations/contract.ts')
  const organizations = await session.authenticated('/api/v1/organizations?limit=20')
  assert.equal(organizations.status, 200)
  const root = parseUnitPage(await organizations.json()).units.find((unit) => unit.parent_id === '' && !unit.parent_hidden)
  assert.ok(root)
  const suffix = randomBytes(8).toString('hex')
  const createdOrg = await session.authorizedWrite('/api/v1/organizations', 'POST', { parent_id: root.id, name: `system-test-${suffix}`, kind: 'department', description: '' })
  assert.equal(createdOrg.status, 201)
  const org = await createdOrg.json()
  const userPassword = randomBytes(20).toString('base64url')
  const userNewPassword = randomBytes(20).toString('base64url')
  const createdAccount = await session.authorizedWrite('/api/v1/accounts', 'POST', { login: `system-${suffix}`, initial_password: userPassword })
  assert.equal(createdAccount.status, 201)
  const account = await createdAccount.json()
  const memberships = await session.authorizedWrite(`/api/v1/organizations/members/${account.id}`, 'PUT', { version: 0, primary: org.id, organizations: [org.id] })
  assert.equal(memberships.status, 200)
  const createdRole = await session.authorizedWrite('/api/v1/authorization/roles', 'POST', { name: `system-role-${suffix}`, permissions: ['user.read'], scope: { kind: 'all', organizations: [], include_descendants: false } })
  assert.equal(createdRole.status, 201)
  const role = await createdRole.json()
  const assignment = await session.authorizedWrite(`/api/v1/authorization/users/${account.id}/roles`, 'PUT', { version: 0, role_ids: [role.id] })
  assert.equal(assignment.status, 200)
  const { parseAccountPage } = await import('../src/features/accounts/contract.ts')
  const list = await session.authenticated(`/api/v1/accounts?limit=20&search=${encodeURIComponent(account.login)}`)
  assert.equal(list.status, 200)
  assert.ok(parseAccountPage(await list.json()).accounts.some((entry) => entry.id === account.id))
  await session.logout()
  assert.equal(session.getSnapshot().status, 'signed-out')
  await session.login(account.login, userPassword)
  assert.equal(session.getSnapshot().account.must_change_password, true)
  for (const path of blockedBeforeChange) {
    assert.equal((await session.authenticated(path)).status, 403, `${path}: new user must change password`)
  }
  await session.changePassword(userPassword, userNewPassword)
  await session.login(account.login, userNewPassword)
  assert.equal((await session.authenticated('/api/v1/accounts?limit=20')).status, 200)
  assert.equal((await session.authenticated('/api/v1/authorization/roles?limit=20')).status, 403)
  assert.equal((await session.authenticated('/api/v1/audit/events?limit=20')).status, 403)
  const readerNav = await session.authenticated('/api/v1/navigation')
  assert.equal(readerNav.status, 200)
  const readerPaths = flatten((await readerNav.json()).entries).map((entry) => entry.path)
  assert.ok(readerPaths.includes('/system/users'))
  assert.equal(readerPaths.includes('/system/roles'), false)
  assert.equal(readerPaths.includes('/system/organizations'), false)
  assert.equal(readerPaths.includes('/system/audit'), false)
  await session.logout()
})
