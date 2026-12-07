import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'

// This deliberately checks visible literals/imports, not every possible way
// of constructing an endpoint at runtime; review still has a role.
function referencesBusiness(source) {
  return /\/api\/v1\/(?:sample|collection|monitoring|discovery|alarms)(?:\/|["'`])/i.test(source) || /(?:features|contexts)\/(?:sample|collection|monitoring|discovery|alarms)(?:\/|["'])/i.test(source)
}
test('shared session code does not depend on business modules', async () => {
  assert.equal(referencesBusiness('const path = "/api/v1/sample/files"'), true)
  assert.equal(referencesBusiness('import x from "@/features/sample/api"'), true)
  assert.equal(referencesBusiness('const path = "/api/v1/auth/login"'), false)
  const code = await readFile(new URL('../packages/browser-session/src/index.ts', import.meta.url), 'utf8')
  assert.equal(referencesBusiness(code), false)
})
