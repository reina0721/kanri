import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const WEB_ROOT = path.resolve(import.meta.dirname, '../..')

function collectFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...collectFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.test.ts') && !entry.name.endsWith('.test.tsx')) {
      out.push(full)
    }
  }
  return out
}

describe('architecture: host-ports isolation in new packages', () => {
  it('forbids raw localStorage/sessionStorage/navigator.clipboard in packages/app-shell and packages/domains', () => {
    const violations: string[] = []
    for (const sub of ['packages/app-shell', 'packages/domains']) {
      for (const file of collectFiles(path.join(WEB_ROOT, sub))) {
        const content = fs.readFileSync(file, 'utf8')
        if (/\blocalStorage\b|\bsessionStorage\b|navigator\.clipboard\.writeText/.test(content)) {
          violations.push(path.relative(WEB_ROOT, file))
        }
      }
    }
    expect(violations).toEqual([])
  })
})
