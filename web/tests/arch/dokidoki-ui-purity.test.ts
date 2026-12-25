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
    else if (/\.(ts|tsx)$/.test(entry.name)) out.push(full)
  }
  return out
}

describe('architecture: dokidoki UI purity & legacy retirement', () => {
  it('physically retired legacy shadcn/Radix files, 118KB index.css, components.json, and LICENSE.upstream', () => {
    expect(fs.existsSync(path.join(WEB_ROOT, 'src/components/ui'))).toBe(false)
    expect(fs.existsSync(path.join(WEB_ROOT, 'src/index.css'))).toBe(false)
    expect(fs.existsSync(path.join(WEB_ROOT, 'components.json'))).toBe(false)
    expect(fs.existsSync(path.join(WEB_ROOT, 'LICENSE.upstream'))).toBe(false)
  })

  it('has zero @radix-ui dependencies in package.json and zero @radix-ui or components/ui imports in source', () => {
    const pkg = JSON.parse(fs.readFileSync(path.join(WEB_ROOT, 'package.json'), 'utf8')) as {
      dependencies?: Record<string, string>
      devDependencies?: Record<string, string>
    }
    const allDeps = [...Object.keys(pkg.dependencies ?? {}), ...Object.keys(pkg.devDependencies ?? {})]
    expect(allDeps.filter((d) => d.startsWith('@radix-ui/'))).toEqual([])
    expect(allDeps).toContain('@base-ui/react')

    const violations: string[] = []
    for (const dir of ['src', 'packages']) {
      for (const file of collectFiles(path.join(WEB_ROOT, dir))) {
        const content = fs.readFileSync(file, 'utf8')
        if (/from\s+['"]@radix-ui\//.test(content) || /from\s+['"]@\/components\/ui\//.test(content)) {
          violations.push(path.relative(WEB_ROOT, file))
        }
      }
    }
    expect(violations).toEqual([])
  }, 30_000)
})
