import assert from 'node:assert/strict'
import { test } from 'node:test'
import { resolveBusinessPage } from '../src/workbench/routes.ts'

test('only registered business routes visible in server navigation are resolved', () => {
  const page = () => null
  const routes = { '/resources/inventory': page, '/system/users': page, '/': page, '/?view=menu-settings': page }
  assert.equal(resolveBusinessPage(routes, '/resources/inventory', 'CMDB'), page)
  assert.equal(resolveBusinessPage(routes, '/resources/inventory', undefined), undefined)
  for (const path of ['/system/users', '/', '/?view=menu-settings', '/unknown', '/resources/inventory?x=1']) {
    assert.equal(resolveBusinessPage(routes, path, 'Visible'), undefined)
  }
})
