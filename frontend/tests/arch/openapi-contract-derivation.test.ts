import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

describe('OpenAPI & site-config contract derivation', () => {
  it('verifies generated OpenAPI and site-config contract files exist and are non-empty', () => {
    const openapiPath = path.join(
      FRONTEND_ROOT,
      'packages',
      'contracts-sdk',
      'src',
      'generated',
      'openapi.d.ts',
    )
    const siteConfigPath = path.join(
      FRONTEND_ROOT,
      'packages',
      'contracts-sdk',
      'src',
      'generated',
      'site-config.d.ts',
    )

    expect(fs.existsSync(openapiPath)).toBe(true)
    expect(fs.statSync(openapiPath).size).toBeGreaterThan(10_000)
    expect(fs.existsSync(siteConfigPath)).toBe(true)
    expect(fs.statSync(siteConfigPath).size).toBeGreaterThan(100)
  })

  it('verifies contracts-sdk and apps/web consume generated OpenAPI & site-config contracts', () => {
    const sdkIndex = fs.readFileSync(
      path.join(FRONTEND_ROOT, 'packages', 'contracts-sdk', 'src', 'index.ts'),
      'utf8',
    )
    expect(sdkIndex).toContain('./generated/openapi.d.ts')
    expect(sdkIndex).toContain('./generated/site-config.d.ts')

    const webClient = fs.readFileSync(
      path.join(FRONTEND_ROOT, 'apps', 'web', 'src', 'lib', 'api', 'client.ts'),
      'utf8',
    )
    expect(webClient).toContain('@kanri/contracts-sdk/generated')
    expect(webClient).toContain('openapi-fetch')
  })
})
