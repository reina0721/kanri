import fs from 'node:fs'
import path from 'node:path'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')
const ENCAPSULATED_UI_IMPORT_RE = /^(?:@base-ui|@radix-ui|sonner|lucide-react)(?:\/|$)/

function listSourceFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (
      entry.name === 'node_modules' ||
      entry.name === 'dist' ||
      entry.name === '.next' ||
      entry.name === '.output' ||
      entry.name === 'generated'
    ) {
      continue
    }
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listSourceFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.test.ts') && !entry.name.endsWith('.test.tsx')) {
      out.push(full)
    }
  }
  return out
}

function collectModuleSpecifiers(filePath: string): string[] {
  const src = fs.readFileSync(filePath, 'utf8')
  const scriptKind = filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS
  const sourceFile = ts.createSourceFile(filePath, src, ts.ScriptTarget.Latest, false, scriptKind)
  const specifiers: string[] = []

  const visit = (node: ts.Node): void => {
    if (
      (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) &&
      node.moduleSpecifier &&
      ts.isStringLiteral(node.moduleSpecifier)
    ) {
      specifiers.push(node.moduleSpecifier.text)
    } else if (
      ts.isCallExpression(node) &&
      node.expression.kind === ts.SyntaxKind.ImportKeyword &&
      node.arguments.length === 1
    ) {
      const firstArg = node.arguments[0]
      if (firstArg && ts.isStringLiteral(firstArg)) {
        specifiers.push(firstArg.text)
      }
    }
    ts.forEachChild(node, visit)
  }

  visit(sourceFile)
  return specifiers
}

describe('Monorepo package boundaries', () => {
  it('enforces zero cross-domain imports across packages/domains/*', () => {
    const domainsDir = path.join(FRONTEND_ROOT, 'packages', 'domains')
    const domains = fs
      .readdirSync(domainsDir, { withFileTypes: true })
      .filter((d) => d.isDirectory())
      .map((d) => d.name)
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

  it('keeps packages/host-ports and packages/contracts-sdk strictly React-free', () => {
    const violations: string[] = []
    for (const pkg of ['host-ports', 'contracts-sdk']) {
      for (const file of listSourceFiles(path.join(FRONTEND_ROOT, 'packages', pkg, 'src'))) {
        const src = fs.readFileSync(file, 'utf8')
        if (/from\s+['"](react|react-dom|next|@base-ui\/react|@radix-ui\/)/.test(src)) {
          violations.push(path.relative(FRONTEND_ROOT, file))
        }
      }
    }
    expect(violations).toEqual([])
  })

  it('enforces design-system encapsulation on packages/app-shell, packages/domains/*, and apps/desktop-win', () => {
    const roots = [
      path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'src'),
      path.join(FRONTEND_ROOT, 'packages', 'domains'),
      path.join(FRONTEND_ROOT, 'apps', 'desktop-win', 'src'),
    ]
    const violations: string[] = []

    for (const root of roots) {
      for (const file of listSourceFiles(root)) {
        const rel = path.relative(FRONTEND_ROOT, file).split(path.sep).join('/')
        for (const spec of collectModuleSpecifiers(file)) {
          if (ENCAPSULATED_UI_IMPORT_RE.test(spec)) {
            violations.push(`${rel} directly imports encapsulated UI dependency "${spec}"`)
          }
        }
      }
    }

    expect(violations).toEqual([])
  })
})
