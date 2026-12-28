import fs from 'node:fs'
import path from 'node:path'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')
const WEB_SRC_ROOT = path.join(FRONTEND_ROOT, 'apps', 'web', 'src')
const WORKSPACE_LAYOUT_PATH = path.join(WEB_SRC_ROOT, 'routes', '_workspace', 'route.tsx')

const SAFE_DEFERRED_HOOKS = new Set([
  'useEffect',
  'useLayoutEffect',
  'useInsertionEffect',
  'useCallback',
])

const SYNC_RENDER_CALLERS = new Set([
  'useState',
  'useMemo',
  'map',
  'filter',
  'flatMap',
  'reduce',
  'reduceRight',
  'some',
  'every',
  'find',
  'forEach',
])

const RESPONSIVE_HIDE_RE = /^(?:sm|md|lg|xl|2xl):hidden$/
const RESPONSIVE_SHOW_RE = /^(?:sm|md|lg|xl|2xl):(?:block|flex|inline-flex|grid|contents)$/

function listWebSourceFiles(dir: string): string[] {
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
    if (entry.isDirectory()) {
      out.push(...listWebSourceFiles(full))
    } else if (
      /\.(ts|tsx)$/.test(entry.name) &&
      !entry.name.endsWith('.test.ts') &&
      !entry.name.endsWith('.test.tsx') &&
      !entry.name.endsWith('.spec.ts') &&
      !entry.name.endsWith('.spec.tsx')
    ) {
      out.push(full)
    }
  }
  return out.sort()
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

function isOutletTagName(tagName: ts.JsxTagNameExpression): boolean {
  if (ts.isIdentifier(tagName)) return tagName.text === 'Outlet'
  if (ts.isPropertyAccessExpression(tagName)) return tagName.name.text === 'Outlet'
  return false
}

function collectLocalJsxVariables(body: ts.Block): Map<string, ts.Expression> {
  const vars = new Map<string, ts.Expression>()
  for (const stmt of body.statements) {
    if (!ts.isVariableStatement(stmt)) continue
    for (const decl of stmt.declarationList.declarations) {
      if (ts.isIdentifier(decl.name) && decl.initializer) {
        vars.set(decl.name.text, decl.initializer)
      }
    }
  }
  return vars
}

function maxSimultaneousOutletMounts(
  node: ts.Node,
  localVars: ReadonlyMap<string, ts.Expression>,
  visitedVars = new Set<string>(),
): number {
  if (ts.isParenthesizedExpression(node)) {
    return maxSimultaneousOutletMounts(node.expression, localVars, visitedVars)
  }

  if (ts.isIdentifier(node)) {
    const varInit = localVars.get(node.text)
    if (varInit && !visitedVars.has(node.text)) {
      const nextVisited = new Set(visitedVars)
      nextVisited.add(node.text)
      return maxSimultaneousOutletMounts(varInit, localVars, nextVisited)
    }
    return 0
  }

  if (ts.isJsxExpression(node)) {
    if (!node.expression) return 0
    return maxSimultaneousOutletMounts(node.expression, localVars, visitedVars)
  }

  if (ts.isConditionalExpression(node)) {
    return Math.max(
      maxSimultaneousOutletMounts(node.whenTrue, localVars, visitedVars),
      maxSimultaneousOutletMounts(node.whenFalse, localVars, visitedVars),
    )
  }

  if (ts.isBinaryExpression(node)) {
    const kind = node.operatorToken.kind
    if (kind === ts.SyntaxKind.AmpersandAmpersandToken) {
      return maxSimultaneousOutletMounts(node.right, localVars, visitedVars)
    }
    if (kind === ts.SyntaxKind.BarBarToken || kind === ts.SyntaxKind.QuestionQuestionToken) {
      return Math.max(
        maxSimultaneousOutletMounts(node.left, localVars, visitedVars),
        maxSimultaneousOutletMounts(node.right, localVars, visitedVars),
      )
    }
    return (
      maxSimultaneousOutletMounts(node.left, localVars, visitedVars) +
      maxSimultaneousOutletMounts(node.right, localVars, visitedVars)
    )
  }

  if (ts.isJsxSelfClosingElement(node)) {
    let total = isOutletTagName(node.tagName) ? 1 : 0
    for (const prop of node.attributes.properties) {
      total += maxSimultaneousOutletMounts(prop, localVars, visitedVars)
    }
    return total
  }

  if (ts.isJsxElement(node)) {
    let total = isOutletTagName(node.openingElement.tagName) ? 1 : 0
    for (const prop of node.openingElement.attributes.properties) {
      total += maxSimultaneousOutletMounts(prop, localVars, visitedVars)
    }
    for (const child of node.children) {
      total += maxSimultaneousOutletMounts(child, localVars, visitedVars)
    }
    return total
  }

  if (ts.isJsxFragment(node)) {
    let total = 0
    for (const child of node.children) {
      total += maxSimultaneousOutletMounts(child, localVars, visitedVars)
    }
    return total
  }

  if (ts.isJsxAttribute(node)) {
    return node.initializer
      ? maxSimultaneousOutletMounts(node.initializer, localVars, visitedVars)
      : 0
  }

  if (ts.isArrayLiteralExpression(node)) {
    let total = 0
    for (const el of node.elements) {
      total += maxSimultaneousOutletMounts(el, localVars, visitedVars)
    }
    return total
  }

  if (ts.isCallExpression(node)) {
    let total = maxSimultaneousOutletMounts(node.expression, localVars, visitedVars)
    for (const arg of node.arguments) {
      total += maxSimultaneousOutletMounts(arg, localVars, visitedVars)
    }
    return total
  }

  return 0
}

function collectStringLiterals(node: ts.Node): string[] {
  const out: string[] = []
  const visit = (n: ts.Node): void => {
    if (ts.isStringLiteral(n) || ts.isNoSubstitutionTemplateLiteral(n)) {
      out.push(n.text)
    } else if (ts.isTemplateExpression(n)) {
      out.push(n.head.text)
      for (const span of n.templateSpans) {
        out.push(span.literal.text)
      }
    }
    ts.forEachChild(n, visit)
  }
  visit(node)
  return out
}

function extractResponsiveHideViolation(el: ts.JsxOpeningElement): string | null {
  for (const prop of el.attributes.properties) {
    if (!ts.isJsxAttribute(prop) || !ts.isIdentifier(prop.name) || prop.name.text !== 'className') {
      continue
    }
    if (!prop.initializer) continue
    const rawStrings = collectStringLiterals(prop.initializer)
    const tokens = rawStrings.flatMap((s) => s.trim().split(/\s+/).filter(Boolean))
    const hideToken = tokens.find((tok) => RESPONSIVE_HIDE_RE.test(tok))
    if (hideToken) {
      return `className contains "${hideToken}"`
    }
    if (tokens.includes('hidden')) {
      const showToken = tokens.find((tok) => RESPONSIVE_SHOW_RE.test(tok))
      if (showToken) {
        return `className pairs "hidden" with "${showToken}"`
      }
    }
  }
  return null
}

function collectShallowReturnExpressions(body: ts.Block): ts.Expression[] {
  const returns: ts.Expression[] = []
  const visit = (node: ts.Node): void => {
    if (
      ts.isFunctionDeclaration(node) ||
      ts.isFunctionExpression(node) ||
      ts.isArrowFunction(node) ||
      ts.isMethodDeclaration(node)
    ) {
      return
    }
    if (ts.isReturnStatement(node) && node.expression) {
      returns.push(node.expression)
      return
    }
    ts.forEachChild(node, visit)
  }
  ts.forEachChild(body, visit)
  return returns
}

function getCallCalleeName(call: ts.CallExpression): string | null {
  const expr = unwrapExpression(call.expression)
  if (ts.isIdentifier(expr)) return expr.text
  if (ts.isPropertyAccessExpression(expr)) return expr.name.text
  return null
}

function isPasskeySupportedCall(node: ts.Node): node is ts.CallExpression {
  if (!ts.isCallExpression(node)) return false
  return getCallCalleeName(node) === 'isPasskeySupported'
}

function getEnclosingFunctionName(fn: ts.FunctionLikeDeclaration): string | null {
  if (fn.name && ts.isIdentifier(fn.name)) {
    return fn.name.text
  }
  let carrier: ts.Node = fn
  while (carrier.parent && ts.isParenthesizedExpression(carrier.parent)) {
    carrier = carrier.parent
  }
  if (carrier.parent && ts.isVariableDeclaration(carrier.parent) && ts.isIdentifier(carrier.parent.name)) {
    return carrier.parent.name.text
  }
  return null
}

function functionShallowBodyContainsJsx(fn: ts.FunctionLikeDeclaration): boolean {
  if (!fn.body) return false
  let found = false
  const visit = (node: ts.Node): void => {
    if (found) return
    if (
      ts.isJsxElement(node) ||
      ts.isJsxSelfClosingElement(node) ||
      ts.isJsxFragment(node)
    ) {
      found = true
      return
    }
    if (
      ts.isFunctionDeclaration(node) ||
      ts.isFunctionExpression(node) ||
      ts.isArrowFunction(node) ||
      ts.isMethodDeclaration(node)
    ) {
      return
    }
    ts.forEachChild(node, visit)
  }
  visit(fn.body)
  return found
}

function isSafeDeferredPasskeyCall(call: ts.CallExpression): boolean {
  let current: ts.Node = call
  while (current.parent) {
    const parent = current.parent
    if (
      ts.isArrowFunction(parent) ||
      ts.isFunctionExpression(parent) ||
      ts.isFunctionDeclaration(parent) ||
      ts.isMethodDeclaration(parent)
    ) {
      let fnCarrier: ts.Node = parent
      while (fnCarrier.parent && ts.isParenthesizedExpression(fnCarrier.parent)) {
        fnCarrier = fnCarrier.parent
      }
      const container = fnCarrier.parent

      if (
        container &&
        ts.isCallExpression(container) &&
        container.arguments.some((arg) => arg === fnCarrier)
      ) {
        const calleeName = getCallCalleeName(container)
        if (calleeName && SAFE_DEFERRED_HOOKS.has(calleeName)) {
          return true
        }
        if (calleeName && SYNC_RENDER_CALLERS.has(calleeName)) {
          current = container
          continue
        }
        return true
      }

      if (container && ts.isCallExpression(container) && container.expression === fnCarrier) {
        current = container
        continue
      }

      if (
        container &&
        ts.isJsxExpression(container) &&
        container.parent &&
        ts.isJsxAttribute(container.parent)
      ) {
        return true
      }

      const fnName = getEnclosingFunctionName(parent)
      if (fnName && /^use[A-Z]/.test(fnName)) {
        return false
      }
      if (functionShallowBodyContainsJsx(parent)) {
        return false
      }
      return true
    }
    current = parent
  }

  return false
}

function findWorkspaceLayoutComponent(sourceFile: ts.SourceFile): ts.FunctionLikeDeclaration | null {
  const namedFns = new Map<string, ts.FunctionLikeDeclaration>()
  let defaultFn: ts.FunctionLikeDeclaration | null = null

  for (const stmt of sourceFile.statements) {
    if (ts.isFunctionDeclaration(stmt)) {
      if (stmt.modifiers?.some((m) => m.kind === ts.SyntaxKind.DefaultKeyword)) {
        defaultFn = stmt
      }
      if (stmt.name) {
        namedFns.set(stmt.name.text, stmt)
      }
    } else if (ts.isVariableStatement(stmt)) {
      for (const decl of stmt.declarationList.declarations) {
        if (ts.isIdentifier(decl.name) && decl.initializer) {
          const init = unwrapExpression(decl.initializer)
          if (ts.isArrowFunction(init) || ts.isFunctionExpression(init)) {
            namedFns.set(decl.name.text, init)
          }
        }
      }
    } else if (ts.isExportAssignment(stmt) && !stmt.isExportEquals) {
      const expr = unwrapExpression(stmt.expression)
      if (ts.isArrowFunction(expr) || ts.isFunctionExpression(expr)) {
        defaultFn = expr
      } else if (ts.isIdentifier(expr)) {
        defaultFn = namedFns.get(expr.text) ?? null
      }
    }
  }

  // Prefer TanStack Router `createFileRoute('/_workspace')({ component: ... })`
  let routeComponent: ts.FunctionLikeDeclaration | null = null
  const visit = (node: ts.Node): void => {
    if (routeComponent) return
    if (
      ts.isCallExpression(node) &&
      ts.isCallExpression(node.expression) &&
      getCallCalleeName(node.expression) === 'createFileRoute'
    ) {
      const configArg = node.arguments[0]
      if (configArg && ts.isObjectLiteralExpression(configArg)) {
        for (const prop of configArg.properties) {
          if (
            ts.isPropertyAssignment(prop) &&
            ts.isIdentifier(prop.name) &&
            prop.name.text === 'component'
          ) {
            const val = unwrapExpression(prop.initializer)
            if (ts.isArrowFunction(val) || ts.isFunctionExpression(val)) {
              routeComponent = val
            } else if (ts.isIdentifier(val)) {
              routeComponent = namedFns.get(val.text) ?? null
            }
          } else if (
            ts.isMethodDeclaration(prop) &&
            ts.isIdentifier(prop.name) &&
            prop.name.text === 'component'
          ) {
            routeComponent = prop
          }
        }
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(sourceFile)

  return routeComponent ?? defaultFn
}

describe('Never-Twice SSR & layout invariants', () => {
  it('ensures apps/web/src/routes/_workspace/route.tsx never double-mounts <Outlet /> across CSS-hidden desktop/mobile branches', () => {
    expect(fs.existsSync(WORKSPACE_LAYOUT_PATH)).toBe(true)

    const src = fs.readFileSync(WORKSPACE_LAYOUT_PATH, 'utf8')
    const sourceFile = ts.createSourceFile(
      WORKSPACE_LAYOUT_PATH,
      src,
      ts.ScriptTarget.Latest,
      true,
      ts.ScriptKind.TSX,
    )

    const layoutFn = findWorkspaceLayoutComponent(sourceFile)
    expect(layoutFn).not.toBeNull()
    expect(layoutFn?.body).toBeDefined()

    const localVars =
      layoutFn?.body && ts.isBlock(layoutFn.body)
        ? collectLocalJsxVariables(layoutFn.body)
        : new Map<string, ts.Expression>()

    const outletVarNames = new Set<string>()
    for (const [name, init] of localVars.entries()) {
      if (maxSimultaneousOutletMounts(init, localVars) > 0) {
        outletVarNames.add(name)
      }
    }

    const returnExprs =
      layoutFn?.body && ts.isBlock(layoutFn.body)
        ? collectShallowReturnExpressions(layoutFn.body)
        : layoutFn?.body
          ? [layoutFn.body]
          : []
    expect(returnExprs.length).toBeGreaterThan(0)

    const maxMountsPerReturn = returnExprs.map((expr) =>
      maxSimultaneousOutletMounts(expr, localVars),
    )
    const peakSimultaneousMounts = Math.max(0, ...maxMountsPerReturn)
    expect(peakSimultaneousMounts).toBe(1)

    let outletOccurrences = 0
    const cssHiddenAncestorViolations: string[] = []
    const visit = (node: ts.Node): void => {
      const isOutletNode =
        (ts.isJsxSelfClosingElement(node) && isOutletTagName(node.tagName)) ||
        (ts.isJsxElement(node) && isOutletTagName(node.openingElement.tagName))

      if (isOutletNode) {
        outletOccurrences += 1
      }

      const isOutletVarRef =
        ts.isJsxExpression(node) &&
        node.expression &&
        ts.isIdentifier(unwrapExpression(node.expression)) &&
        outletVarNames.has((unwrapExpression(node.expression) as ts.Identifier).text)

      if (isOutletNode || isOutletVarRef) {
        let ancestor: ts.Node | undefined = node.parent
        while (ancestor) {
          if (ts.isJsxElement(ancestor)) {
            const violation = extractResponsiveHideViolation(ancestor.openingElement)
            if (violation) {
              const { line } = sourceFile.getLineAndCharacterOfPosition(ancestor.getStart(sourceFile))
              cssHiddenAncestorViolations.push(
                `line ${line + 1}: <Outlet /> wrapped inside CSS-hidden container (${violation})`,
              )
            }
          }
          ancestor = ancestor.parent
        }
      }
      ts.forEachChild(node, visit)
    }

    if (layoutFn) {
      visit(layoutFn)
    }

    expect(outletOccurrences).toBe(1)
    expect(cssHiddenAncestorViolations).toEqual([])
  })

  it('ensures apps/web/src/** never calls isPasskeySupported() synchronously during SSR/JSX render without useEffect mount state', () => {
    const files = listWebSourceFiles(WEB_SRC_ROOT)
    expect(files.length).toBeGreaterThan(20)

    const violations: string[] = []
    for (const filePath of files) {
      const src = fs.readFileSync(filePath, 'utf8')
      if (!src.includes('isPasskeySupported')) continue

      const scriptKind = filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS
      const sourceFile = ts.createSourceFile(filePath, src, ts.ScriptTarget.Latest, true, scriptKind)
      const rel = path.relative(FRONTEND_ROOT, filePath).split(path.sep).join('/')

      const visit = (node: ts.Node): void => {
        if (isPasskeySupportedCall(node) && !isSafeDeferredPasskeyCall(node)) {
          const { line } = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile))
          violations.push(
            `${rel}:${line + 1} calls isPasskeySupported() during render instead of inside useEffect/event handler`,
          )
        }
        ts.forEachChild(node, visit)
      }

      visit(sourceFile)
    }

    expect(violations).toEqual([])
  })
})
