import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

function listSourceFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === '.output' || entry.name === 'generated') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listSourceFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.test.ts') && !entry.name.endsWith('.test.tsx')) {
      out.push(full)
    }
  }
  return out
}

describe('Monorepo unidirectional package boundaries', () => {
  it('enforces zero cross-domain imports across packages/domains/*', () => {
    const domainsDir = path.join(FRONTEND_ROOT, 'packages', 'domains')
    const domains = fs.readdirSync(domainsDir, { withFileTypes: true }).filter(d => d.isDirectory()).map(d => d.name)
    const violations: string[] = []

    for (const domain of domains) {
      const files = listSourceFiles(path.join(domainsDir, domain, 'src'))
      for (const file of files) {
        const src = fs.readFileSync(file, 'utf8')
        const matches = src.matchAll(/from\s+['"](@kanri\/domain-([^'"]+))['"]/g)
        for (const m of matches) {
          if (m[2] !== domain) {
            violations.push(`${path.relative(FRONTEND_ROOT, file)} imports sibling domain ${m[1]}`)
          }
        }
      }
    }
    expect(violations).toEqual([])
  })

  it('keeps host-ports and contracts-sdk strictly React-free', () => {
    const violations: string[] = []
    for (const pkg of ['host-ports', 'contracts-sdk']) {
      for (const file of listSourceFiles(path.join(FRONTEND_ROOT, 'packages', pkg, 'src'))) {
        const src = fs.readFileSync(file, 'utf8')
        if (/from\s+['"](react|react-dom|@base-ui\/react)['"]/.test(src)) {
          violations.push(path.relative(FRONTEND_ROOT, file))
        }
      }
    }
    expect(violations).toEqual([])
  })
})
