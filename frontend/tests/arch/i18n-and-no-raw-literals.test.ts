import fs from 'node:fs'
import path from 'node:path'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')
const REQUIRED_LOCALES = ['zh-Hans', 'zh-Hant', 'en', 'ja', 'ko'] as const

function listTsxFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === '.output') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listTsxFiles(full))
    else if (entry.name.endsWith('.tsx') && !entry.name.includes('.test.')) out.push(full)
  }
  return out
}

describe('Five-locale parity & full-tree AST zero bare English UI literals', () => {
  it('verifies 100% key parity across zh-Hans, zh-Hant, en, ja, ko for app-shell and all 14 domains', () => {
    const localeDirs = [
      path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'locales'),
      ...fs
        .readdirSync(path.join(FRONTEND_ROOT, 'packages', 'domains'), { withFileTypes: true })
        .filter(d => d.isDirectory())
        .map(d => path.join(FRONTEND_ROOT, 'packages', 'domains', d.name, 'locales')),
    ]

    const violations: string[] = []
    for (const dir of localeDirs) {
      let baseKeys: string[] | null = null
      for (const loc of REQUIRED_LOCALES) {
        const fp = path.join(dir, `${loc}.json`)
        if (!fs.existsSync(fp)) {
          violations.push(`missing ${path.relative(FRONTEND_ROOT, fp)}`)
          continue
        }
        const parsed = JSON.parse(fs.readFileSync(fp, 'utf8')) as Record<string, string>
        const keys = Object.keys(parsed).sort()
        if (!baseKeys) baseKeys = keys
        else if (JSON.stringify(keys) !== JSON.stringify(baseKeys)) {
          violations.push(`key mismatch in ${path.relative(FRONTEND_ROOT, fp)}`)
        }
      }
    }
    expect(violations).toEqual([])
  })

  it('scans full TypeScript AST across packages/app-shell, packages/domains/*, and apps/* for raw UI text', () => {
    const files = [
      ...listTsxFiles(path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'src')),
      ...listTsxFiles(path.join(FRONTEND_ROOT, 'packages', 'domains')),
      ...listTsxFiles(path.join(FRONTEND_ROOT, 'apps')),
    ]
    const violations: string[] = []
    const naturalWord = /[A-Za-z]{3,}/

    for (const file of files) {
      const code = fs.readFileSync(file, 'utf8')
      const sf = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
      const visit = (node: ts.Node) => {
        if (ts.isJsxText(node)) {
          const txt = node.getText(sf).trim()
          if (txt && naturalWord.test(txt)) {
            violations.push(`${path.relative(FRONTEND_ROOT, file)}: raw JSX text "${txt}"`)
          }
        }
        ts.forEachChild(node, visit)
      }
      visit(sf)
    }
    expect(violations).toEqual([])
  })
})
