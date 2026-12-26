import { createElement, useMemo, type ReactNode } from 'react'
import { CopyButton } from '../actions/CopyButton.tsx'

const LATEX_SYMBOLS: Readonly<Record<string, string>> = {
  alpha: 'α',
  beta: 'β',
  gamma: 'γ',
  delta: 'δ',
  epsilon: 'ϵ',
  varepsilon: 'ε',
  zeta: 'ζ',
  eta: 'η',
  theta: 'θ',
  vartheta: 'ϑ',
  iota: 'ι',
  kappa: 'κ',
  lambda: 'λ',
  mu: 'μ',
  nu: 'ν',
  xi: 'ξ',
  pi: 'π',
  rho: 'ρ',
  sigma: 'σ',
  tau: 'τ',
  upsilon: 'υ',
  phi: 'ϕ',
  varphi: 'φ',
  chi: 'χ',
  psi: 'ψ',
  omega: 'ω',
  Gamma: 'Γ',
  Delta: 'Δ',
  Theta: 'Θ',
  Lambda: 'Λ',
  Xi: 'Ξ',
  Pi: 'Π',
  Sigma: 'Σ',
  Phi: 'Φ',
  Psi: 'Ψ',
  Omega: 'Ω',
  infty: '∞',
  partial: '∂',
  nabla: '∇',
  forall: '∀',
  exists: '∃',
  in: '∈',
  notin: '∉',
  subset: '⊂',
  subseteq: '⊆',
  cup: '∪',
  cap: '∩',
  emptyset: '∅',
  cdot: '·',
  times: '×',
  div: '÷',
  pm: '±',
  mp: '∓',
  leq: '≤',
  le: '≤',
  geq: '≥',
  ge: '≥',
  neq: '≠',
  ne: '≠',
  approx: '≈',
  equiv: '≡',
  sim: '∼',
  propto: '∝',
  to: '→',
  rightarrow: '→',
  leftarrow: '←',
  leftrightarrow: '↔',
  Rightarrow: '⇒',
  Leftarrow: '⇐',
  Leftrightarrow: '⇔',
  mapsto: '↦',
  sum: '∑',
  prod: '∏',
  int: '∫',
  oint: '∮',
  ldots: '…',
  cdots: '⋯',
  quad: '\u2003',
  qquad: '\u2003\u2003',
}

const BIG_OPERATORS = new Set(['∑', '∏', '∫', '∮', 'lim'])

const BLACKBOARD_BOLD: Readonly<Record<string, string>> = {
  C: 'ℂ',
  E: '𝔼',
  N: 'ℕ',
  P: 'ℙ',
  Q: 'ℚ',
  R: 'ℝ',
  Z: 'ℤ',
}

function mEl(tag: string, props: Record<string, unknown> | null, ...children: ReactNode[]): ReactNode {
  return createElement(tag, props, ...children)
}

interface Cursor {
  readonly src: string
  pos: number
}

function skipWs(c: Cursor): void {
  while (c.pos < c.src.length && /\s/.test(c.src[c.pos] ?? '')) {
    c.pos += 1
  }
}

function readBalancedGroup(c: Cursor, openChar = '{', closeChar = '}'): string {
  skipWs(c)
  if (c.src[c.pos] !== openChar) {
    if (c.src[c.pos] === '\\') {
      const start = c.pos
      c.pos += 1
      while (c.pos < c.src.length && /[a-zA-Z]/.test(c.src[c.pos] ?? '')) c.pos += 1
      return c.src.slice(start, c.pos)
    }
    const ch = c.src[c.pos] ?? ''
    if (ch) c.pos += 1
    return ch
  }
  c.pos += 1
  let depth = 1
  const start = c.pos
  while (c.pos < c.src.length && depth > 0) {
    const ch = c.src[c.pos]
    if (ch === '\\') {
      c.pos += 2
      continue
    }
    if (ch === openChar) depth += 1
    else if (ch === closeChar) depth -= 1
    c.pos += 1
  }
  return c.src.slice(start, Math.max(start, c.pos - 1))
}

function parseAtom(c: Cursor, keyPrefix: string, seq: { n: number }): { node: ReactNode; isBigOp?: boolean } | null {
  skipWs(c)
  if (c.pos >= c.src.length) return null
  const ch = c.src[c.pos]!

  if (ch === '{') {
    const inner = readBalancedGroup(c, '{', '}')
    return { node: parseExpression(inner, `${keyPrefix}-g${seq.n++}`) }
  }

  if (ch === '\\') {
    c.pos += 1
    if (c.pos >= c.src.length) return null
    const nextCh = c.src[c.pos]!
    if (!/[a-zA-Z]/.test(nextCh)) {
      c.pos += 1
      if (nextCh === ',' || nextCh === ';' || nextCh === ':') {
        return { node: mEl('mspace', { key: `${keyPrefix}-sp${seq.n++}`, width: '0.22em' }) }
      }
      return { node: mEl('mo', { key: `${keyPrefix}-esc${seq.n++}` }, nextCh) }
    }
    const cmdStart = c.pos
    while (c.pos < c.src.length && /[a-zA-Z]/.test(c.src[c.pos] ?? '')) c.pos += 1
    const cmd = c.src.slice(cmdStart, c.pos)

    if (cmd === 'left' || cmd === 'right') {
      skipWs(c)
      const delim = c.src[c.pos] ?? ''
      if (delim === '\\') {
        c.pos += 1
        const d2 = c.src[c.pos] ?? ''
        c.pos += 1
        return { node: mEl('mo', { key: `${keyPrefix}-dl${seq.n++}` }, d2) }
      }
      if (delim) c.pos += 1
      if (delim === '.') return { node: null }
      return { node: mEl('mo', { key: `${keyPrefix}-dl${seq.n++}` }, delim) }
    }

    if (cmd === 'frac' || cmd === 'dfrac' || cmd === 'tfrac') {
      const num = readBalancedGroup(c)
      const den = readBalancedGroup(c)
      return {
        node: mEl(
          'mfrac',
          { key: `${keyPrefix}-fr${seq.n++}` },
          parseExpression(num, `${keyPrefix}-num${seq.n}`),
          parseExpression(den, `${keyPrefix}-den${seq.n}`),
        ),
      }
    }

    if (cmd === 'sqrt') {
      skipWs(c)
      if (c.src[c.pos] === '[') {
        const rootDeg = readBalancedGroup(c, '[', ']')
        const body = readBalancedGroup(c)
        return {
          node: mEl(
            'mroot',
            { key: `${keyPrefix}-rt${seq.n++}` },
            parseExpression(body, `${keyPrefix}-rtb${seq.n}`),
            parseExpression(rootDeg, `${keyPrefix}-rtd${seq.n}`),
          ),
        }
      }
      const body = readBalancedGroup(c)
      return {
        node: mEl('msqrt', { key: `${keyPrefix}-sq${seq.n++}` }, parseExpression(body, `${keyPrefix}-sqb${seq.n}`)),
      }
    }

    if (cmd === 'text' || cmd === 'textrm' || cmd === ' operatorname' || cmd === 'mathrm') {
      const txt = readBalancedGroup(c)
      return { node: mEl('mtext', { key: `${keyPrefix}-tx${seq.n++}` }, txt) }
    }

    if (cmd === 'mathbf' || cmd === 'boldsymbol') {
      const txt = readBalancedGroup(c)
      return { node: mEl('mi', { key: `${keyPrefix}-bf${seq.n++}`, mathvariant: 'bold' }, txt) }
    }

    if (cmd === 'mathbb') {
      const txt = readBalancedGroup(c).trim()
      const mapped = BLACKBOARD_BOLD[txt] ?? txt
      return { node: mEl('mi', { key: `${keyPrefix}-bb${seq.n++}`, mathvariant: 'double-struck' }, mapped) }
    }

    if (cmd === 'mathcal') {
      const txt = readBalancedGroup(c)
      return { node: mEl('mi', { key: `${keyPrefix}-cal${seq.n++}`, mathvariant: 'script' }, txt) }
    }

    if (cmd === 'overline' || cmd === 'bar' || cmd === 'hat' || cmd === 'vec' || cmd === 'tilde') {
      const body = readBalancedGroup(c)
      const accentGlyph = cmd === 'hat' ? '^' : cmd === 'vec' ? '→' : cmd === 'tilde' ? '~' : '¯'
      return {
        node: mEl(
          'mover',
          { key: `${keyPrefix}-ov${seq.n++}`, accent: 'true' },
          parseExpression(body, `${keyPrefix}-ovb${seq.n}`),
          mEl('mo', null, accentGlyph),
        ),
      }
    }

    if (cmd === 'begin') {
      const env = readBalancedGroup(c).trim()
      const endToken = `\\end{${env}}`
      const endIdx = c.src.indexOf(endToken, c.pos)
      const matrixRaw = endIdx >= 0 ? c.src.slice(c.pos, endIdx) : c.src.slice(c.pos)
      c.pos = endIdx >= 0 ? endIdx + endToken.length : c.src.length
      const rows = matrixRaw
        .split(/\\\\/)
        .map(r => r.trim())
        .filter(Boolean)
      const tableNode = mEl(
        'mtable',
        { key: `${keyPrefix}-mt${seq.n++}` },
        ...rows.map((r, rIdx) =>
          mEl(
            'mtr',
            { key: `${keyPrefix}-mtr-${rIdx}` },
            ...r.split('&').map((cell, cIdx) =>
              mEl(
                'mtd',
                { key: `${keyPrefix}-mtd-${rIdx}-${cIdx}` },
                parseExpression(cell.trim(), `${keyPrefix}-mc-${rIdx}-${cIdx}`),
              ),
            ),
          ),
        ),
      )
      if (env === 'pmatrix') {
        return { node: mEl('mrow', { key: `${keyPrefix}-pm${seq.n++}` }, mEl('mo', null, '('), tableNode, mEl('mo', null, ')')) }
      }
      if (env === 'bmatrix') {
        return { node: mEl('mrow', { key: `${keyPrefix}-bm${seq.n++}` }, mEl('mo', null, '['), tableNode, mEl('mo', null, ']')) }
      }
      return { node: tableNode }
    }

    if (cmd === 'lim' || cmd === 'max' || cmd === 'min' || cmd === 'sup' || cmd === 'inf' || cmd === 'log' || cmd === 'ln' || cmd === 'sin' || cmd === 'cos' || cmd === 'tan' || cmd === 'exp') {
      return {
        node: mEl('mo', { key: `${keyPrefix}-fn${seq.n++}`, movablelimits: 'true' }, cmd),
        isBigOp: cmd === 'lim' || cmd === 'max' || cmd === 'min',
      }
    }

    const sym = LATEX_SYMBOLS[cmd]
    if (sym) {
      const isOp = BIG_OPERATORS.has(sym) || /[+×÷±∓≤≥≠≈≡∼∝→←↔⇒⇐⇔↦∈∉⊂⊆∪∩]/.test(sym)
      return {
        node: mEl(isOp ? 'mo' : 'mi', { key: `${keyPrefix}-sy${seq.n++}` }, sym),
        isBigOp: BIG_OPERATORS.has(sym),
      }
    }

    return { node: mEl('mi', { key: `${keyPrefix}-uk${seq.n++}` }, cmd) }
  }

  // Numbers
  if (/[0-9]/.test(ch)) {
    const start = c.pos
    while (c.pos < c.src.length && /[0-9.]/.test(c.src[c.pos] ?? '')) c.pos += 1
    return { node: mEl('mn', { key: `${keyPrefix}-mn${seq.n++}` }, c.src.slice(start, c.pos)) }
  }

  // Identifiers
  if (/[a-zA-Z]/.test(ch)) {
    c.pos += 1
    return { node: mEl('mi', { key: `${keyPrefix}-mi${seq.n++}` }, ch) }
  }

  // Operators & punctuation
  c.pos += 1
  const mappedChar = ch === '-' ? '−' : ch
  return { node: mEl('mo', { key: `${keyPrefix}-mo${seq.n++}` }, mappedChar) }
}

function parseExpression(latex: string, keyPrefix: string): ReactNode {
  const c: Cursor = { src: latex, pos: 0 }
  const seq = { n: 0 }
  const children: ReactNode[] = []

  while (c.pos < c.src.length) {
    skipWs(c)
    if (c.pos >= c.src.length) break
    if (c.src[c.pos] === '}' || c.src[c.pos] === ']') {
      c.pos += 1
      continue
    }

    const base = parseAtom(c, keyPrefix, seq)
    if (!base) break

    let subNode: ReactNode | null = null
    let supNode: ReactNode | null = null

    for (let pass = 0; pass < 2; pass += 1) {
      skipWs(c)
      const next = c.src[c.pos]
      if (next === '_' && subNode === null) {
        c.pos += 1
        const subRaw = readBalancedGroup(c)
        subNode = parseExpression(subRaw, `${keyPrefix}-sub${seq.n++}`)
      } else if (next === '^' && supNode === null) {
        c.pos += 1
        const supRaw = readBalancedGroup(c)
        supNode = parseExpression(supRaw, `${keyPrefix}-sup${seq.n++}`)
      }
    }

    if (subNode !== null && supNode !== null) {
      children.push(
        mEl(
          base.isBigOp ? 'munderover' : 'msubsup',
          { key: `${keyPrefix}-ss${seq.n++}` },
          base.node ?? mEl('mrow', null),
          subNode,
          supNode,
        ),
      )
    } else if (subNode !== null) {
      children.push(
        mEl(
          base.isBigOp ? 'munder' : 'msub',
          { key: `${keyPrefix}-sb${seq.n++}` },
          base.node ?? mEl('mrow', null),
          subNode,
        ),
      )
    } else if (supNode !== null) {
      children.push(
        mEl(
          base.isBigOp ? 'mover' : 'msup',
          { key: `${keyPrefix}-sp${seq.n++}` },
          base.node ?? mEl('mrow', null),
          supNode,
        ),
      )
    } else if (base.node !== null) {
      children.push(base.node)
    }
  }

  return mEl('mrow', { key: `${keyPrefix}-row` }, ...children)
}

export interface MathFormulaViewProps {
  readonly latex: string
  readonly displayMode?: boolean
  readonly showCopy?: boolean
  readonly testId?: string
}

/**
 * Pure React + Browser-Native `<math>` (MathML) LaTeX typesetter:
 * - Zero `dangerouslySetInnerHTML`, zero external font FOUC, and deterministic SSR hydration
 *   across Chromium, WebKit/Safari, and Firefox.
 * - Supports fractions, radicals, limits, sums/integrals, scripts, Greek letters, Blackboard Bold,
 *   and `pmatrix / bmatrix` matrices with raw LaTeX copy support on display blocks.
 */
export function MathFormulaView({
  latex,
  displayMode = true,
  showCopy = displayMode,
  testId,
}: MathFormulaViewProps) {
  const cleanLatex = latex.trim()
  const mathTree = useMemo(
    () => parseExpression(cleanLatex, 'math'),
    [cleanLatex],
  )

  if (!displayMode) {
    return (
      <span
        className="dkf-math-inline"
        data-testid={testId}
        title={cleanLatex}
      >
        {createElement(
          'math',
          {
            xmlns: 'http://www.w3.org/1998/Math/MathML',
            display: 'inline',
            'aria-label': cleanLatex,
          },
          mathTree,
        )}
      </span>
    )
  }

  return (
    <div className="dkf-math-block" data-testid={testId}>
      <div className="dkf-math-block__stage">
        {createElement(
          'math',
          {
            xmlns: 'http://www.w3.org/1998/Math/MathML',
            display: 'block',
            'aria-label': cleanLatex,
          },
          mathTree,
        )}
      </div>
      {showCopy && cleanLatex ? (
        <div className="dkf-math-block__actions">
          <span className="dkf-math-block__badge">LaTeX</span>
          <CopyButton size="sm" value={cleanLatex} label="LaTeX" copiedLabel="LaTeX" />
        </div>
      ) : null}
    </div>
  )
}
