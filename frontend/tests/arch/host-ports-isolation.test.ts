import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

function listSourceFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listSourceFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.includes('.test.')) out.push(full)
  }
  return out
}

describe('Host-ports isolation', () => {
  it('forbids raw localStorage, sessionStorage, document.cookie, clipboard, and Wails globals in app-shell & domains', () => {
    const targets = [
      ...listSourceFiles(path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'src')),
      ...listSourceFiles(path.join(FRONTEND_ROOT, 'packages', 'domains')),
    ]
    const forbidden = /\b(localStorage|sessionStorage|__KANRI_WAILS__)\b|document\.cookie|navigator\.clipboard\.writeText/
    const violations = targets
      .filter(f => forbidden.test(fs.readFileSync(f, 'utf8')))
      .map(f => path.relative(FRONTEND_ROOT, f))
    expect(violations).toEqual([])
  })
})
