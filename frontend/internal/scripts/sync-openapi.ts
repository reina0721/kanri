import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = path.dirname(fileURLToPath(import.meta.url))
const frontendDir = path.resolve(scriptDir, '../..')
const repoRoot = path.resolve(frontendDir, '..')
const specPath = path.join(repoRoot, 'backend', 'extensions', 'catalog', 'serverfull', 'openapi.generated.json')
const outPath = path.join(frontendDir, 'packages', 'contracts-sdk', 'src', 'generated', 'openapi.d.ts')
const checkMode = process.argv.includes('--check')

if (!fs.existsSync(specPath)) {
  console.error(`Missing backend OpenAPI contract: ${specPath}`)
  process.exit(1)
}

const cliPath = path.join(frontendDir, 'node_modules', 'openapi-typescript', 'bin', 'cli.js')
const tempOut = `${outPath}.tmp`

fs.mkdirSync(path.dirname(outPath), { recursive: true })
execFileSync(process.execPath, [cliPath, specPath, '-o', tempOut], {
  cwd: frontendDir,
  stdio: 'inherit',
})

const header =
  '/* eslint-disable */\n// Auto-generated from backend/extensions/catalog/serverfull/openapi.generated.json. Do not edit manually.\n'
const generated = header + fs.readFileSync(tempOut, 'utf8').replaceAll('\r\n', '\n')
fs.rmSync(tempOut, { force: true })

if (checkMode) {
  if (!fs.existsSync(outPath)) {
    console.error(`Missing generated OpenAPI contract: ${outPath}`)
    process.exit(1)
  }
  const current = fs.readFileSync(outPath, 'utf8').replaceAll('\r\n', '\n')
  if (current !== generated) {
    console.error('OpenAPI contract drift detected! Run `pnpm run sync:openapi` inside frontend/.')
    process.exit(1)
  }
  console.log('OpenAPI contract is synchronized with backend serverfull specification.')
} else {
  fs.writeFileSync(outPath, generated, 'utf8')
  console.log(`Generated OpenAPI types at ${path.relative(frontendDir, outPath)} (${generated.length} bytes).`)
}
