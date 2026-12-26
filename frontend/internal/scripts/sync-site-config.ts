import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = path.dirname(fileURLToPath(import.meta.url))
const frontendDir = path.resolve(scriptDir, '../..')
const repoRoot = path.resolve(frontendDir, '..')
const specPath = path.join(repoRoot, 'backend', 'extensions', 'catalog', 'serverfull', 'openapi.generated.json')
const outPath = path.join(frontendDir, 'packages', 'contracts-sdk', 'src', 'generated', 'site-config.d.ts')
const checkMode = process.argv.includes('--check')

if (!fs.existsSync(specPath)) {
  console.error(`Missing backend OpenAPI contract: ${specPath}`)
  process.exit(1)
}

const rawSpec = fs.readFileSync(specPath, 'utf8')
if (!rawSpec.includes('/api/v1/site/config')) {
  console.error('Backend OpenAPI contract is missing /api/v1/site/config!')
  process.exit(1)
}

const generated = `/* eslint-disable */
// Auto-generated site-config projection from backend/extensions/catalog/serverfull/openapi.generated.json.
import type { components as RootComponents, paths as RootPaths } from './openapi.d.ts'

export type paths = Pick<RootPaths, '/api/v1/site/config'>
export type components = RootComponents
export type SiteConfigResponse = paths['/api/v1/site/config']['get']['responses'][200]['content']['application/json']
`

fs.mkdirSync(path.dirname(outPath), { recursive: true })

if (checkMode) {
  if (!fs.existsSync(outPath)) {
    console.error(`Missing generated site-config contract: ${outPath}`)
    process.exit(1)
  }
  const current = fs.readFileSync(outPath, 'utf8').replaceAll('\r\n', '\n')
  if (current !== generated) {
    console.error('site-config contract drift detected! Run `pnpm run sync:site-config` inside frontend/.')
    process.exit(1)
  }
  console.log('site-config contract is synchronized with backend serverfull specification.')
} else {
  fs.writeFileSync(outPath, generated, 'utf8')
  console.log(`Generated site-config projection at ${path.relative(frontendDir, outPath)} (${generated.length} bytes).`)
}
