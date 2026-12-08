import assert from 'node:assert/strict'
import { test } from 'node:test'

function environment() {
  const channels = new Set()
  let tail = Promise.resolve()
  const lock = { request(_name, _options, fn) { const next = tail.catch(() => {}).then(fn); tail = next.catch(() => {}); return next } }
  class Channel {
    constructor() { this.listeners = []; channels.add(this) }
    addEventListener(_name, fn) { this.listeners.push(fn) }
    postMessage(data) { if (!state.suppressBroadcast) for (const other of channels) if (other !== this) queueMicrotask(() => other.listeners.forEach((fn) => fn({ data }))) }
  }
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { isSecureContext: true } })
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { locks: lock } })
  Object.defineProperty(globalThis, 'BroadcastChannel', { configurable: true, value: Channel })
  const accounts = new Map([['admin', { id: 'admin-id', password: 'initial-password', must: true }], ['other', { id: 'other-id', password: 'other-password', must: false }]])
  const sessions = new Map()
  const tokens = new Map()
  let cookie = ''
  let counter = 0
  const counts = { refresh: 0, replay: 0, password: 0, create: 0, upload: 0 }
  const state = { counts, failRefreshAfterRotation: false, suppressBroadcast: false, failCreateAfterCommit: false, failUploadAfterCommit: false }
  function newToken(s) { const token = `ka1.${s.id}.${++counter}`; tokens.set(token, s); return token }
  function response(status, data) { return new Response(data === undefined ? null : JSON.stringify(data), { status, headers: { 'content-type': 'application/json' } }) }
  globalThis.fetch = async (path, options) => {
    await Promise.resolve()
    const bearer = options.headers.Authorization?.slice(7)
    const current = tokens.get(bearer)
    if (path.endsWith('/login')) {
      const input = JSON.parse(options.body)
      const account = accounts.get(input.login)
      if (!account || account.password !== input.password) return response(401)
      const s = { id: `session-${++counter}`, account, active: true, expired: false, refresh: `refresh-${++counter}` }
      cookie = s.refresh; sessions.set(s.refresh, s)
      return response(200, { access_token: newToken(s), session_id: s.id })
    }
    if (path.endsWith('/refresh')) {
      counts.refresh++
      const s = sessions.get(cookie)
      if (!s || !s.active) return response(401)
      if (s.refresh !== cookie) { counts.replay++; s.active = false; return response(401) }
      s.refresh = `refresh-${++counter}`; cookie = s.refresh; sessions.set(cookie, s); s.expired = false
      if (state.failRefreshAfterRotation) { state.failRefreshAfterRotation = false; throw new Error('lost response') }
      return response(200, { access_token: newToken(s), session_id: s.id })
    }
    if (current?.expired) return response(401, {code: "access_token_expired"})
    if (!current || !current.active) return response(401)
    if (path.endsWith('/session')) return response(current === sessions.get(cookie) ? 204 : 401)
    if (path.endsWith('/me')) return response(200, { account_id: current.account.id, login: current.account.id === 'admin-id' ? 'admin' : 'other', super_admin: true, must_change_password: current.account.must })
    if (path.endsWith('/password')) {
      counts.password++
      const input = JSON.parse(options.body)
      if (input.current_password !== current.account.password) return response(401)
      current.account.password = input.new_password; current.account.must = false; current.active = false; cookie = ''
      return response(204)
    }
    if (path.endsWith('/logout')) { current.active = false; cookie = ''; return response(204) }
    if (path === '/api/v1/accounts' && options.method === 'POST') {
      counts.create++
      if (state.failCreateAfterCommit) throw new Error('lost response')
      return response(201, { id: 'created-id', login: 'created' })
    }
    if (path === '/api/v1/sample/uploads' && options.method === 'POST') {
      counts.upload++
      assert.equal(options.headers['Content-Type'], 'application/octet-stream')
      assert.match(options.headers['Content-Disposition'], /^attachment; filename\*=UTF-8''/)
      assert.equal(options.headers['X-Keel-Request'], '1')
      assert.equal(options.headers['X-Keel-Zone'], 'test-zone')
      assert.ok(options.body instanceof Blob)
      if (state.failUploadAfterCommit) throw new Error('lost upload response')
      return response(201, { id: 'test' })
    }
    if (path === '/api/v1/reports/content' && options.method === 'PUT') {
      counts.upload++
      assert.equal(options.headers['X-Keel-Task'], 'sample')
      assert.ok(options.body instanceof Blob)
      return response(200, { id: 'test' })
    }
    if (path === '/api/v1/navigation') return response(200, { entries: [] })
    return response(404)
  }
  return { state, expireAll: () => { for (const s of sessions.values()) s.expired = true } }
}

let moduleID = 0
async function tab() { return (await import(`../packages/browser-session/dist/index.js?test=${++moduleID}`)).session }
const flush = () => new Promise((resolve) => setImmediate(resolve))

test('first login, wrong password, forced change and logout use real session transitions', async () => {
  const { state } = environment()
  const s = await tab()
  await s.initialize()
  assert.equal(s.getSnapshot().status, 'signed-out')
  await s.login('admin', 'initial-password')
  assert.equal(s.getSnapshot().account.must_change_password, true)
  const refreshBefore = state.counts.refresh
  await assert.rejects(s.changePassword('wrong-password', 'new-password-123'))
  assert.equal(state.counts.password, 1)
  assert.equal(state.counts.refresh, refreshBefore, 'writes confirm the session without rotating credentials')
  await s.changePassword('initial-password', 'new-password-123')
  assert.equal(s.getSnapshot().status, 'signed-out')
  await s.login('admin', 'new-password-123')
  assert.equal(s.getSnapshot().account.must_change_password, false)
  assert.equal((await s.authenticated('/api/v1/navigation')).status, 200)
  await s.logout()
  assert.equal(s.getSnapshot().status, 'signed-out')
})

test('binary uploads revalidate the session and never retry an unknown result', async () => {
  const { state } = environment()
  const a = await tab(); const b = await tab()
  await a.initialize(); await b.initialize(); await a.login('admin', 'initial-password'); await flush()
  const file = new Blob(['synthetic'], { type: 'text/plain' })
  const disposition = "attachment; filename*=UTF-8''test.txt"
  const metadata = { 'Content-Disposition': disposition, 'X-Keel-Zone': 'test-zone' }
  assert.equal((await a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, metadata)).status, 201)
  assert.equal((await a.authorizedBinaryWrite('/api/v1/reports/content', 'PUT', file, { 'X-Keel-Task': 'sample' })).status, 200)
  state.failUploadAfterCommit = true
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, metadata), { message: /结果未知/ })
  assert.equal(state.counts.upload, 3)
  await assert.rejects(a.authorizedBinaryWrite('https://other.example/api/v1/sample/uploads', 'POST', file, metadata))
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads?x=1', 'POST', file, metadata))
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, { 'Content-Disposition': "x\r\nAuthorization: forged" }))
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, { Authorization: 'Bearer forged' }))
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, { 'x-keel-request': '0' }))
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, { 'X-Keel-Zone': 'a', 'x-keel-zone': 'b' }))
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', new Blob([]), metadata))
  state.suppressBroadcast = true
  await b.login('other', 'other-password')
  await assert.rejects(a.authorizedBinaryWrite('/api/v1/sample/uploads', 'POST', file, metadata))
  assert.equal(state.counts.upload, 3)
})

test('two tabs serialize refresh and another login clears the old account', async () => {
  const { state, expireAll } = environment()
  const a = await tab()
  const b = await tab()
  await a.initialize(); await b.initialize()
  await a.login('admin', 'initial-password'); await flush()
  // A newly loaded tab adopts the browser's current session under the same lock.
  const c = await tab(); await c.initialize()
  expireAll()
  const results = await Promise.all([a.authenticated('/api/v1/navigation'), c.authenticated('/api/v1/navigation')])
  assert.deepEqual(results.map((r) => r.status), [200, 200])
  assert.equal(state.counts.replay, 0)
  await b.login('other', 'other-password'); await flush()
  assert.equal(a.getSnapshot().status, 'signed-out')
  assert.equal(c.getSnapshot().status, 'signed-out')
  assert.equal(b.getSnapshot().account.account_id, 'other-id')
})

test('a lost refresh response is not retried automatically', async () => {
  const { state } = environment()
  const a = await tab(); await a.initialize(); await a.login('admin', 'initial-password')
  const b = await tab()
  const before = state.counts.refresh
  state.failRefreshAfterRotation = true
  await b.initialize()
  assert.equal(b.getSnapshot().status, 'unavailable')
  await b.initialize()
  assert.equal(state.counts.refresh, before + 1)
})

test('a delayed cross-tab notification cannot make a write use a different session', async () => {
  const { state } = environment()
  const a = await tab(); const b = await tab()
  await a.initialize(); await b.initialize(); await a.login('admin', 'initial-password'); await flush()
  // Simulate a delayed BroadcastChannel event, including the case where the
  // same account has logged in again with a different refresh session.
  state.suppressBroadcast = true
  await b.login('admin', 'initial-password')
  await assert.rejects(a.changePassword('initial-password', 'new-password-123'))
  assert.equal(state.counts.password, 0)
  assert.equal(a.getSnapshot().status, 'signed-out')
  assert.equal(b.getSnapshot().status, 'ready')
})

test('business writes are not automatically retried when the outcome is unknown', async () => {
  const { state } = environment()
  const a = await tab(); await a.initialize(); await a.login('admin', 'initial-password')
  state.failCreateAfterCommit = true
  await assert.rejects(a.authorizedWrite('/api/v1/accounts', 'POST', { login: 'created', initial_password: 'test-password-01' }), { name: 'Error', message: /结果未知/ })
  assert.equal(state.counts.create, 1)
  await assert.rejects(a.authorizedWrite('https://other.example/api/v1/accounts', 'POST', {}))
  await assert.rejects(a.authorizedWrite('/api/v1/authorization/roles/id?version=1', 'DELETE', undefined))
  await assert.rejects(a.authorizedWrite('/api/v1/authorization/roles/id', 'DELETE', undefined, new URLSearchParams('version=1&version=2')))
  await assert.rejects(a.authorizedWrite('/api/v1/authorization/roles/id', 'POST', {}, new URLSearchParams('version=1')))
  await assert.rejects(a.authorizedWrite('/api/v1/authorization/roles/id', 'DELETE', undefined, new URLSearchParams('version=0')))
  assert.equal(state.counts.create, 1)
})

test('twenty expired requests share one refresh', async () => {
  const { state, expireAll } = environment()
  const a = await tab()
  await a.initialize()
  await a.login('admin', 'initial-password')
  expireAll()
  const before = state.counts.refresh
  const result = await Promise.all(Array.from({length: 20},
    () => a.authenticated('/api/v1/navigation')))
  assert.ok(result.every(r => r.status === 200))
  assert.equal(state.counts.refresh, before + 1)
})
