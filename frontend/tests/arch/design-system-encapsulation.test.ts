import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

function listSourceFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === '.output') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listSourceFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.includes('.test.')) out.push(full)
  }
  return out
}

describe('Design-system encapsulation & zero legacy shims', () => {
  it('forbids @base-ui/react, @radix-ui/*, sonner, and CompoundPrimitives outside design-system', () => {
    const targets = [
      ...listSourceFiles(path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'src')),
      ...listSourceFiles(path.join(FRONTEND_ROOT, 'packages', 'domains')),
      ...listSourceFiles(path.join(FRONTEND_ROOT, 'apps')),
    ]
    const forbidden = /from\s+['"](@base-ui\/react|@radix-ui\/|sonner|.*CompoundPrimitives)/
    const violations = targets
      .filter(f => forbidden.test(fs.readFileSync(f, 'utf8')))
      .map(f => path.relative(FRONTEND_ROOT, f))
    expect(violations).toEqual([])
  })

  it('proves negative control catches CompoundPrimitives and @radix-ui', () => {
    const sample = `import { Dialog } from '@radix-ui/react-dialog'`
    expect(/from\s+['"](@base-ui\/react|@radix-ui\/|sonner|.*CompoundPrimitives)/.test(sample)).toBe(true)
  })
})
