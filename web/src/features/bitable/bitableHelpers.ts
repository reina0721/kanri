import type { BitableField, BitableSelectOption } from '@/lib/api/bitable'

export function getFieldOptions(field: BitableField): BitableSelectOption[] {
  const raw = field.config?.options
  if (!Array.isArray(raw)) return []
  return raw
    .filter((o): o is Record<string, unknown> => Boolean(o && typeof o === 'object'))
    .map((o) => ({
      id: String(o.id ?? o.label ?? ''),
      label: String(o.label ?? o.id ?? ''),
      color: typeof o.color === 'string' ? o.color : 'blue',
    }))
    .filter((o) => o.id !== '')
}

/**
 * Zero-eval safe recursive-descent arithmetic expression evaluator supporting +, -, *, /, parentheses, and unary minus.
 */
export function safeEvalArithmetic(input: string): number | null {
  const tokens = input.match(/\d+(?:\.\d+)?|[+\-*/()]/g)
  if (!tokens) return null
  if (tokens.join('') !== input.replace(/\s+/g, '')) return null

  let pos = 0
  const peek = () => tokens[pos]
  const consume = () => tokens[pos++]

  const parseExpr = (): number => {
    let left = parseTerm()
    while (peek() === '+' || peek() === '-') {
      const op = consume()
      const right = parseTerm()
      left = op === '+' ? left + right : left - right
    }
    return left
  }

  const parseTerm = (): number => {
    let left = parseFactor()
    while (peek() === '*' || peek() === '/') {
      const op = consume()
      const right = parseFactor()
      left = op === '*' ? left * right : right === 0 ? NaN : left / right
    }
    return left
  }

  const parseFactor = (): number => {
    if (peek() === '+') {
      consume()
      return parseFactor()
    }
    if (peek() === '-') {
      consume()
      return -parseFactor()
    }
    if (peek() === '(') {
      consume()
      const val = parseExpr()
      if (consume() !== ')') return NaN
      return val
    }
    const tok = consume()
    if (!tok) return NaN
    return Number(tok)
  }

  const result = parseExpr()
  if (pos !== tokens.length || !Number.isFinite(result)) return null
  return result
}
