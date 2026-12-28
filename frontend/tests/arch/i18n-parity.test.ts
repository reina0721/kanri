import fs from 'node:fs'
import path from 'node:path'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')
const REQUIRED_LOCALES = ['zh-Hans', 'zh-Hant', 'en', 'ja', 'ko'] as const
const REQUIRED_LOCALES_SET = new Set<string>(REQUIRED_LOCALES)

function collectLeafKeys(obj: unknown, prefix = ''): string[] {
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) {
    return prefix ? [prefix] : []
  }
  const keys: string[] = []
  for (const [k, v] of Object.entries(obj as Record<string, unknown>)) {
    const next = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      keys.push(...collectLeafKeys(v, next))
    } else {
      keys.push(next)
    }
  }
  return keys.sort()
}

function formatKeyDiff(baseKeys: readonly string[], targetKeys: readonly string[]): string {
  const baseSet = new Set(baseKeys)
  const targetSet = new Set(targetKeys)
  const missing = baseKeys.filter((k) => !targetSet.has(k))
  const extra = targetKeys.filter((k) => !baseSet.has(k))
  return `missing=[${missing.slice(0, 5).join(', ')}] extra=[${extra.slice(0, 5).join(', ')}]`
}

function listRelativeJsonFiles(dir: string, base = dir): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listRelativeJsonFiles(full, base))
    else if (entry.name.endsWith('.json')) {
      out.push(path.relative(base, full).split(path.sep).join('/'))
    }
  }
  return out.sort()
}

function assertLocaleTreeParity(localesRoot: string, requiredFile?: string): string[] {
  const baseLocale = REQUIRED_LOCALES[0]
  const baseFiles = listRelativeJsonFiles(path.join(localesRoot, baseLocale))
  const baseFileSet = new Set(baseFiles)
  const violations: string[] = []

  if (requiredFile && !baseFileSet.has(requiredFile)) {
    violations.push(`missing required base file ${baseLocale}/${requiredFile}`)
  }

  for (const locale of REQUIRED_LOCALES.slice(1)) {
    const targetFiles = listRelativeJsonFiles(path.join(localesRoot, locale))
    for (const extraFile of targetFiles) {
      if (!baseFileSet.has(extraFile)) {
        violations.push(`extra file ${locale}/${extraFile} not present in ${baseLocale}/`)
      }
    }
  }

  for (const relFile of baseFiles) {
    const baseJson: unknown = JSON.parse(
      fs.readFileSync(path.join(localesRoot, baseLocale, relFile), 'utf8'),
    )
    const baseKeys = collectLeafKeys(baseJson)
    // Empty catalogs are valid placeholders (strings live in feature i18n bundles); parity below keeps all locales symmetric.

    for (const locale of REQUIRED_LOCALES.slice(1)) {
      const targetPath = path.join(localesRoot, locale, relFile)
      if (!fs.existsSync(targetPath)) {
        violations.push(`missing ${locale}/${relFile}`)
        continue
      }
      const targetJson: unknown = JSON.parse(fs.readFileSync(targetPath, 'utf8'))
      const targetKeys = collectLeafKeys(targetJson)
      if (JSON.stringify(targetKeys) !== JSON.stringify(baseKeys)) {
        violations.push(`${locale}/${relFile} mismatch: ${formatKeyDiff(baseKeys, targetKeys)}`)
      }
    }
  }

  return violations
}

function unwrapExpression(expr: ts.Expression): ts.Expression {
  let current = expr
  while (
    ts.isParenthesizedExpression(current) ||
    ts.isAsExpression(current) ||
    ts.isSatisfiesExpression(current) ||
    ts.isTypeAssertionExpression(current) ||
    ts.isNonNullExpression(current)
  ) {
    current = current.expression
  }
  return current
}

function getPropertyNameText(name: ts.PropertyName): string | null {
  if (
    ts.isIdentifier(name) ||
    ts.isStringLiteral(name) ||
    ts.isNumericLiteral(name) ||
    ts.isNoSubstitutionTemplateLiteral(name)
  ) {
    return name.text
  }
  return null
}

function collectTopLevelConsts(sourceFile: ts.SourceFile): Map<string, ts.Expression> {
  const consts = new Map<string, ts.Expression>()
  for (const stmt of sourceFile.statements) {
    if (!ts.isVariableStatement(stmt)) continue
    for (const decl of stmt.declarationList.declarations) {
      if (ts.isIdentifier(decl.name) && decl.initializer) {
        consts.set(decl.name.text, unwrapExpression(decl.initializer))
      }
    }
  }
  return consts
}

function resolveToObjectLiteral(
  rawExpr: ts.Expression,
  topLevelConsts: ReadonlyMap<string, ts.Expression>,
  visited = new Set<string>(),
): ts.ObjectLiteralExpression | null {
  const expr = unwrapExpression(rawExpr)
  if (ts.isObjectLiteralExpression(expr)) return expr
  if (ts.isIdentifier(expr)) {
    const target = topLevelConsts.get(expr.text)
    if (target && !visited.has(expr.text)) {
      const nextVisited = new Set(visited)
      nextVisited.add(expr.text)
      return resolveToObjectLiteral(target, topLevelConsts, nextVisited)
    }
  }
  return null
}

function collectAstLeafKeys(
  rawExpr: ts.Expression,
  topLevelConsts: ReadonlyMap<string, ts.Expression>,
  prefix = '',
  visited = new Set<string>(),
): string[] {
  const expr = unwrapExpression(rawExpr)
  if (ts.isIdentifier(expr)) {
    const target = topLevelConsts.get(expr.text)
    if (target && !visited.has(expr.text)) {
      const nextVisited = new Set(visited)
      nextVisited.add(expr.text)
      return collectAstLeafKeys(target, topLevelConsts, prefix, nextVisited)
    }
    return prefix ? [prefix] : []
  }

  if (!ts.isObjectLiteralExpression(expr)) {
    return prefix ? [prefix] : []
  }

  const keys: string[] = []
  for (const prop of expr.properties) {
    if (ts.isPropertyAssignment(prop)) {
      const propName = getPropertyNameText(prop.name)
      if (!propName) continue
      const nextPrefix = prefix ? `${prefix}.${propName}` : propName
      keys.push(...collectAstLeafKeys(prop.initializer, topLevelConsts, nextPrefix, visited))
    } else if (ts.isShorthandPropertyAssignment(prop)) {
      const propName = prop.name.text
      const nextPrefix = prefix ? `${prefix}.${propName}` : propName
      const target = topLevelConsts.get(propName)
      if (target && !visited.has(propName)) {
        const nextVisited = new Set(visited)
        nextVisited.add(propName)
        keys.push(...collectAstLeafKeys(target, topLevelConsts, nextPrefix, nextVisited))
      } else {
        keys.push(nextPrefix)
      }
    } else if (ts.isSpreadAssignment(prop)) {
      keys.push(...collectAstLeafKeys(prop.expression, topLevelConsts, prefix, visited))
    }
  }

  return Array.from(new Set(keys)).sort()
}

function extractLocaleBundleMap(
  topLevelConsts: ReadonlyMap<string, ts.Expression>,
): Map<string, ts.Expression> | null {
  for (const expr of topLevelConsts.values()) {
    if (!ts.isObjectLiteralExpression(expr)) continue
    const entries = new Map<string, ts.Expression>()
    let matchedLocaleCount = 0
    let hasObjectBundleValue = false

    for (const prop of expr.properties) {
      if (ts.isPropertyAssignment(prop)) {
        const propName = getPropertyNameText(prop.name)
        if (!propName || !REQUIRED_LOCALES_SET.has(propName)) continue
        matchedLocaleCount++
        entries.set(propName, prop.initializer)
        if (resolveToObjectLiteral(prop.initializer, topLevelConsts)) {
          hasObjectBundleValue = true
        }
      } else if (ts.isShorthandPropertyAssignment(prop)) {
        const propName = prop.name.text
        if (!REQUIRED_LOCALES_SET.has(propName)) continue
        matchedLocaleCount++
        entries.set(propName, prop.name)
        if (resolveToObjectLiteral(prop.name, topLevelConsts)) {
          hasObjectBundleValue = true
        }
      }
    }

    if (matchedLocaleCount >= 2 && hasObjectBundleValue) {
      return entries
    }
  }
  return null
}

function listFeatureI18nFiles(): string[] {
  const featuresRoot = path.join(FRONTEND_ROOT, 'apps', 'web', 'src', 'features')
  if (!fs.existsSync(featuresRoot)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(featuresRoot, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue
    const candidate = path.join(featuresRoot, entry.name, 'i18n.ts')
    if (fs.existsSync(candidate)) {
      out.push(candidate)
    }
  }
  return out.sort()
}

describe('Five-locale parity across apps/web, apps/desktop-win, and packages/*', () => {
  it('verifies 100% deep key parity across en, zh-Hans, zh-Hant, ja, ko in apps/web/src/locales/*', () => {
    const localesRoot = path.join(FRONTEND_ROOT, 'apps', 'web', 'src', 'locales')
    const baseFiles = listRelativeJsonFiles(path.join(localesRoot, REQUIRED_LOCALES[0]))
    expect(baseFiles.length).toBeGreaterThan(10)

    const violations = assertLocaleTreeParity(localesRoot)
    expect(violations).toEqual([])
  })

  it('verifies 100% deep key parity across en, zh-Hans, zh-Hant, ja, ko in apps/desktop-win/src/locales/*', () => {
    const localesRoot = path.join(FRONTEND_ROOT, 'apps', 'desktop-win', 'src', 'locales')
    const baseDesktopPath = path.join(localesRoot, REQUIRED_LOCALES[0], 'desktop.json')
    expect(fs.existsSync(baseDesktopPath)).toBe(true)

    const baseDesktopKeys = collectLeafKeys(JSON.parse(fs.readFileSync(baseDesktopPath, 'utf8')))
    expect(baseDesktopKeys.length).toBeGreaterThan(100)

    const violations = assertLocaleTreeParity(localesRoot, 'desktop.json')
    expect(violations).toEqual([])
  })

  it('verifies 100% key parity across zh-Hans, zh-Hant, en, ja, ko in packages/i18n, packages/app-shell & packages/domains/*', () => {
    const i18nLocalesDir = path.join(FRONTEND_ROOT, 'packages', 'i18n', 'src', 'locales')
    expect(fs.existsSync(i18nLocalesDir)).toBe(true)

    const localeDirs = [
      i18nLocalesDir,
      path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'locales'),
      ...fs
        .readdirSync(path.join(FRONTEND_ROOT, 'packages', 'domains'), { withFileTypes: true })
        .filter((d) => d.isDirectory())
        .map((d) => path.join(FRONTEND_ROOT, 'packages', 'domains', d.name, 'locales')),
    ]

    const violations: string[] = []
    for (const dir of localeDirs) {
      if (!fs.existsSync(dir)) continue
      let baseKeys: string[] | null = null
      for (const loc of REQUIRED_LOCALES) {
        const fp = path.join(dir, `${loc}.json`)
        const rel = path.relative(FRONTEND_ROOT, fp).split(path.sep).join('/')
        if (!fs.existsSync(fp)) {
          violations.push(`missing ${rel}`)
          continue
        }
        const parsed: unknown = JSON.parse(fs.readFileSync(fp, 'utf8'))
        const keys = collectLeafKeys(parsed)
        if (keys.length === 0) {
          violations.push(`empty locale catalog ${rel}`)
        }
        if (!baseKeys) baseKeys = keys
        else if (JSON.stringify(keys) !== JSON.stringify(baseKeys)) {
          violations.push(`key mismatch in ${rel}: ${formatKeyDiff(baseKeys, keys)}`)
        }
      }
    }
    expect(violations).toEqual([])
  })

  it('verifies 100% deep key parity across en, zh-Hans, zh-Hant, ja, ko in apps/web/src/features/*/i18n.ts', () => {
    const featureI18nFiles = listFeatureI18nFiles()
    expect(featureI18nFiles.length).toBeGreaterThanOrEqual(8)

    const violations: string[] = []
    for (const filePath of featureI18nFiles) {
      const rel = path.relative(FRONTEND_ROOT, filePath).split(path.sep).join('/')
      const src = fs.readFileSync(filePath, 'utf8')
      const sourceFile = ts.createSourceFile(filePath, src, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
      const topLevelConsts = collectTopLevelConsts(sourceFile)
      const localeBundles = extractLocaleBundleMap(topLevelConsts)

      if (!localeBundles) {
        violations.push(`${rel}: could not locate 5-locale bundle map`)
        continue
      }

      const missingLocales = REQUIRED_LOCALES.filter((loc) => !localeBundles.has(loc))
      if (missingLocales.length > 0) {
        violations.push(`${rel}: missing locales [${missingLocales.join(', ')}]`)
        continue
      }

      const baseLocale = REQUIRED_LOCALES[0]
      const baseExpr = localeBundles.get(baseLocale)
      if (!baseExpr) {
        violations.push(`${rel}: missing base locale ${baseLocale}`)
        continue
      }

      const baseKeys = collectAstLeafKeys(baseExpr, topLevelConsts)
      if (baseKeys.length === 0) {
        violations.push(`${rel}: ${baseLocale} bundle resolved to 0 keys`)
        continue
      }

      for (const locale of REQUIRED_LOCALES.slice(1)) {
        const targetExpr = localeBundles.get(locale)
        if (!targetExpr) {
          violations.push(`${rel}: missing locale ${locale}`)
          continue
        }
        const targetKeys = collectAstLeafKeys(targetExpr, topLevelConsts)
        if (JSON.stringify(targetKeys) !== JSON.stringify(baseKeys)) {
          violations.push(`${rel} (${locale} vs ${baseLocale}): ${formatKeyDiff(baseKeys, targetKeys)}`)
        }
      }
    }

    expect(violations).toEqual([])
  })
})
