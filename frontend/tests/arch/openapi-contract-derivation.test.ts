import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

describe('OpenAPI & site-config contract derivation', () => {
  it('ensures contracts-sdk references generated OpenAPI & site-config types', () => {
    const sdkIndex = fs.readFileSync(
      path.join(FRONTEND_ROOT, 'packages', 'contracts-sdk', 'src', 'index.ts'),
      'utf8',
    )
    expect(sdkIndex).toContain('./generated/openapi.d.ts')
    expect(sdkIndex).toContain('./generated/site-config.d.ts')
  })
})
