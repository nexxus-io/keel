import assert from 'node:assert/strict'
import { mkdtemp, mkdir, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { test } from 'node:test'

test('color check rejects literal UI colors and accepts semantic theme values', async () => {
  const dir = await mkdtemp(path.join(tmpdir(), 'keel-colors-'))
  try {
    await mkdir(path.join(dir, 'src'))
    const script = fileURLToPath(new URL('../scripts/check-colors.mjs', import.meta.url))
    await writeFile(path.join(dir, 'src', 'theme.css'), ':root { --primary: #123456; }\n')
    await writeFile(path.join(dir, 'src', 'page.tsx'), 'const style = "bg-red-500"\n')
    let result = spawnSync(process.execPath, [script], { cwd: dir, encoding: 'utf8' })
    assert.notEqual(result.status, 0)
    assert.match(result.stderr, /src\/page.tsx:1:/)
    await writeFile(path.join(dir, 'src', 'page.tsx'), 'const style = "bg-primary"\n')
    result = spawnSync(process.execPath, [script], { cwd: dir, encoding: 'utf8' })
    assert.equal(result.status, 0, result.stderr)
  } finally { await rm(dir, { recursive: true, force: true }) }
})
