// Production UI colors live in src/theme.css. Explicit data colors can use
// a scoped exception on the same line: color-check-allow: <business reason>.
import { readdir, readFile } from 'node:fs/promises'
import path from 'node:path'

const hardcodedColor = /#[\da-f]{3,4}\b|#[\da-f]{6}(?:[\da-f]{2})?\b|\b(?:rgb|hsl|oklch|oklab|lab|lch)a?\(\s*[-.\d]|\b(?:bg|text|border|ring|fill|stroke|from|via|to)-(?:black|white|(?:gray|slate|neutral|zinc|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\d{2,3})\b/i
for (const entry of await readdir('src', { recursive: true, withFileTypes: true })) {
  const file = path.relative('.', path.join(entry.parentPath, entry.name)).split(path.sep).join('/')
  if (!entry.isFile() || !/\.(?:css|[jt]sx?)$/.test(file)) continue
  // Unmodified upstream CSS uses black as an opacity mask, not a UI color.
  if (file === 'src/vendor/shadcn/tailwind.css') continue
  if (['src/theme.css', 'src/utils/shadcn-ui-theme-presets.ts', 'src/utils/tweakcn-theme-presets.ts', 'src/config/theme-import-example.ts'].includes(file) || /(?:\/(__fixtures__|testdata)\/|\.(?:test|spec)\.)/.test(file)) continue
  const lines = (await readFile(file, 'utf8')).split('\n')
  lines.forEach((line, index) => {
    const match = hardcodedColor.exec(line)
    if (match && !/color-check-allow:\s*\S/.test(line)) {
      console.error(`${file}:${index + 1}:${match.index + 1} 请用语义主题变量替换 ${match[0]}`)
      process.exitCode = 1
    }
  })
}
