import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const WEB_ROOT = path.resolve(import.meta.dirname, '../..')

describe('architecture: OpenAPI contract derivation', () => {
  it('retired web/src/lib/api/types.ts and derives types through @kanri/contracts-sdk', () => {
    expect(fs.existsSync(path.join(WEB_ROOT, 'src/lib/api/types.ts'))).toBe(false)
    expect(fs.existsSync(path.join(WEB_ROOT, 'packages/contracts-sdk/src/generated.d.ts'))).toBe(true)
    const sdkIndex = fs.readFileSync(path.join(WEB_ROOT, 'packages/contracts-sdk/src/index.ts'), 'utf8')
    expect(sdkIndex).toContain("from './generated.d.ts'")
  })
})
