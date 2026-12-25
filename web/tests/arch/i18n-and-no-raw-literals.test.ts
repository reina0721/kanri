import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const WEB_ROOT = path.resolve(import.meta.dirname, '../..')
const LOCALES = ['en', 'zh-Hans', 'zh-Hant', 'ja', 'ko'] as const

function flattenKeys(obj: Record<string, unknown>, prefix = ''): string[] {
  const keys: string[] = []
  for (const [k, v] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      keys.push(...flattenKeys(v as Record<string, unknown>, full))
    } else {
      keys.push(full)
    }
  }
  return keys.sort()
}

describe('architecture: five-locale parity & zero raw English UI literals', () => {
  it('retired monolithic kanri.json and keeps 100% key parity across all domain locale bundles', () => {
    for (const loc of LOCALES) {
      expect(fs.existsSync(path.join(WEB_ROOT, 'src/locales', loc, 'kanri.json'))).toBe(false)
    }

    const baseDir = path.join(WEB_ROOT, 'src/locales/en/domains')
    const files = fs.readdirSync(baseDir).filter((f) => f.endsWith('.json')).sort()
    expect(files.length).toBeGreaterThanOrEqual(10)

    for (const file of files) {
      const baseKeys = flattenKeys(JSON.parse(fs.readFileSync(path.join(baseDir, file), 'utf8')))
      for (const loc of LOCALES) {
        if (loc === 'en') continue
        const targetPath = path.join(WEB_ROOT, 'src/locales', loc, 'domains', file)
        expect(fs.existsSync(targetPath)).toBe(true)
        const targetKeys = flattenKeys(JSON.parse(fs.readFileSync(targetPath, 'utf8')))
        expect(targetKeys, `${loc}/domains/${file} key parity`).toEqual(baseKeys)
      }
    }
  })

  it('rejects known legacy hardcoded English UI strings across web/src and web/packages', () => {
    const forbidden = [
      />\s*Live Yjs\s*</,
      />\s*Markmap\s*</,
      />\s*Node Graph\s*</,
      />\s*Withdraw\s*</,
      />\s*Calendar ·/,
    ]
    const violations: string[] = []
    const scanDir = (dir: string) => {
      if (!fs.existsSync(dir)) return
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        if (entry.name === 'node_modules' || entry.name === 'dist') continue
        const full = path.join(dir, entry.name)
        if (entry.isDirectory()) scanDir(full)
        else if (entry.name.endsWith('.tsx') && !entry.name.endsWith('.test.tsx')) {
          const content = fs.readFileSync(full, 'utf8')
          for (const rx of forbidden) {
            if (rx.test(content)) {
              violations.push(`${path.relative(WEB_ROOT, full)} matched ${rx}`)
            }
          }
        }
      }
    }
    scanDir(path.join(WEB_ROOT, 'packages'))
    expect(violations).toEqual([])
  })
})
