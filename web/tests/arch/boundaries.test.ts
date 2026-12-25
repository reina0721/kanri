import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const WEB_ROOT = path.resolve(import.meta.dirname, '../..')
const PACKAGES_DIR = path.join(WEB_ROOT, 'packages')

function collectSourceFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...collectSourceFiles(full))
    } else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.test.ts') && !entry.name.endsWith('.test.tsx')) {
      out.push(full)
    }
  }
  return out
}

const LAYER_ORDER: Record<string, number> = {
  'host-ports': 0,
  'contracts-sdk': 1,
  i18n: 1,
  'design-system': 2,
  'app-shell': 3,
  domains: 4,
}

describe('architecture: unidirectional package boundaries', () => {
  it('enforces acyclic layering host-ports <- contracts-sdk/i18n <- design-system <- app-shell <- domains', () => {
    const violations: string[] = []
    for (const [pkgName, level] of Object.entries(LAYER_ORDER)) {
      const pkgDir = path.join(PACKAGES_DIR, pkgName)
      for (const file of collectSourceFiles(pkgDir)) {
        const content = fs.readFileSync(file, 'utf8')
        const matches = content.matchAll(/from\s+['"]@kanri\/([^/'"]+)/g)
        for (const m of matches) {
          const dep = m[1]
          const depLevel = LAYER_ORDER[dep]
          if (depLevel !== undefined && depLevel > level) {
            violations.push(`${path.relative(WEB_ROOT, file)} (layer ${pkgName}=${level}) imports higher layer @kanri/${dep} (${depLevel})`)
          }
        }
      }
    }
    expect(violations).toEqual([])
  })
})
