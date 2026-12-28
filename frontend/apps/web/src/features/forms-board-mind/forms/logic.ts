import { z } from 'zod'
import type {
  FormDefinition,
  FormLogicRule,
  FormQuestion,
  LogicCondition,
} from './types'
import { extractMatrixAxes } from './types'

export interface LogicEvaluationResult {
  hiddenQuestionIds: Set<string>
  hiddenPageIds: Set<string>
  jumpTargetPageId: string | null
  jumpToEnd: boolean
}

function isEmptyValue(val: unknown): boolean {
  if (val === undefined || val === null) return true
  if (typeof val === 'string') return val.trim().length === 0
  if (Array.isArray(val)) return val.length === 0
  if (typeof val === 'object') {
    const entries = Object.values(val as Record<string, unknown>)
    return entries.length === 0 || entries.every((v) => isEmptyValue(v))
  }
  return false
}

function toNumeric(val: unknown): number | null {
  if (typeof val === 'number' && Number.isFinite(val)) return val
  if (typeof val === 'string' && val.trim() !== '') {
    const n = Number(val)
    return Number.isFinite(n) ? n : null
  }
  return null
}

function stringifyAnswer(val: unknown): string {
  if (val === undefined || val === null) return ''
  if (typeof val === 'string') return val
  if (typeof val === 'number' || typeof val === 'boolean') return String(val)
  if (Array.isArray(val)) return val.map(stringifyAnswer).join(',')
  if (typeof val === 'object') return JSON.stringify(val)
  return ''
}

export function evaluateCondition(
  condition: LogicCondition,
  answers: Record<string, unknown>,
): boolean {
  const actual = answers[condition.questionId]
  const expected = condition.value

  switch (condition.operator) {
    case 'empty':
      return isEmptyValue(actual)
    case 'not_empty':
      return !isEmptyValue(actual)
    case 'eq': {
      if (Array.isArray(actual)) {
        return actual.some((item) => String(item) === String(expected ?? ''))
      }
      const nActual = toNumeric(actual)
      const nExpected = toNumeric(expected)
      if (nActual !== null && nExpected !== null) return nActual === nExpected
      return stringifyAnswer(actual).trim() === stringifyAnswer(expected).trim()
    }
    case 'neq': {
      if (Array.isArray(actual)) {
        return !actual.some((item) => String(item) === String(expected ?? ''))
      }
      const nActual = toNumeric(actual)
      const nExpected = toNumeric(expected)
      if (nActual !== null && nExpected !== null) return nActual !== nExpected
      return stringifyAnswer(actual).trim() !== stringifyAnswer(expected).trim()
    }
    case 'contains': {
      const needle = stringifyAnswer(expected).trim().toLowerCase()
      if (!needle) return false
      if (Array.isArray(actual)) {
        return actual.some((item) => stringifyAnswer(item).toLowerCase().includes(needle))
      }
      return stringifyAnswer(actual).toLowerCase().includes(needle)
    }
    case 'gt': {
      const a = toNumeric(actual)
      const b = toNumeric(expected)
      return a !== null && b !== null && a > b
    }
    case 'lt': {
      const a = toNumeric(actual)
      const b = toNumeric(expected)
      return a !== null && b !== null && a < b
    }
    default:
      return false
  }
}

export function isRuleMatched(
  rule: FormLogicRule,
  answers: Record<string, unknown>,
): boolean {
  if (!rule.conditions || rule.conditions.length === 0) return false
  if (rule.matchMode === 'any') {
    return rule.conditions.some((c) => evaluateCondition(c, answers))
  }
  return rule.conditions.every((c) => evaluateCondition(c, answers))
}

export function evaluateFormLogic(
  rules: FormLogicRule[] | undefined,
  answers: Record<string, unknown>,
  activePageQuestionIds?: Set<string>,
): LogicEvaluationResult {
  const safeRules = rules ?? []
  const controlledShowQuestions = new Set<string>()
  const controlledShowPages = new Set<string>()

  for (const rule of safeRules) {
    for (const action of rule.actions ?? []) {
      if (action.type === 'show_question' && action.targetId) {
        controlledShowQuestions.add(action.targetId)
      }
      if (action.type === 'show_page' && action.targetId) {
        controlledShowPages.add(action.targetId)
      }
    }
  }

  // Questions/pages gated by `show_*` start hidden until a matching rule activates them.
  const hiddenQuestionIds = new Set<string>(controlledShowQuestions)
  const hiddenPageIds = new Set<string>(controlledShowPages)
  let jumpTargetPageId: string | null = null
  let jumpToEnd = false

  for (const rule of safeRules) {
    if (!isRuleMatched(rule, answers)) continue
    const ruleTriggeredOnActivePage =
      !activePageQuestionIds ||
      rule.conditions.some((c) => activePageQuestionIds.has(c.questionId))

    for (const action of rule.actions ?? []) {
      switch (action.type) {
        case 'show_question':
          if (action.targetId) hiddenQuestionIds.delete(action.targetId)
          break
        case 'hide_question':
          if (action.targetId) hiddenQuestionIds.add(action.targetId)
          break
        case 'show_page':
          if (action.targetId) hiddenPageIds.delete(action.targetId)
          break
        case 'jump_page':
          if (ruleTriggeredOnActivePage && action.targetId) {
            jumpTargetPageId = action.targetId
          }
          break
        case 'jump_end':
          if (ruleTriggeredOnActivePage) {
            jumpToEnd = true
          }
          break
        default:
          break
      }
    }
  }

  return { hiddenQuestionIds, hiddenPageIds, jumpTargetPageId, jumpToEnd }
}

export interface ValidationFailure {
  key:
    | 'required'
    | 'otherRequired'
    | 'minLength'
    | 'maxLength'
    | 'minValue'
    | 'maxValue'
    | 'email'
    | 'url'
    | 'phone'
    | 'pattern'
    | 'minSelect'
    | 'maxSelect'
    | 'matrixIncomplete'
  params?: Record<string, string | number>
}

const EMAIL_REGEX = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const PHONE_REGEX = /^[+\d][\d\s\-()]{5,20}$/

export function validateQuestionAnswer(
  question: FormQuestion,
  value: unknown,
): ValidationFailure | null {
  if (question.type === 'section_divider') return null

  const empty = isEmptyValue(value)
  if (question.required && empty) {
    return { key: 'required' }
  }
  if (empty) return null

  const v = question.validation ?? {}

  if (
    question.type === 'short_text' ||
    question.type === 'long_text' ||
    question.type === 'email' ||
    question.type === 'phone' ||
    question.type === 'url'
  ) {
    const str = String(value).trim()
    if (v.minLength !== undefined && str.length < v.minLength) {
      return { key: 'minLength', params: { n: v.minLength } }
    }
    if (v.maxLength !== undefined && str.length > v.maxLength) {
      return { key: 'maxLength', params: { n: v.maxLength } }
    }
    if (question.type === 'email' && !EMAIL_REGEX.test(str)) {
      return { key: 'email' }
    }
    if (question.type === 'url') {
      try {
        const parsed = new URL(str)
        if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
          return { key: 'url' }
        }
      } catch {
        return { key: 'url' }
      }
    }
    if (question.type === 'phone' && !PHONE_REGEX.test(str)) {
      return { key: 'phone' }
    }
    if (v.pattern) {
      try {
        const re = new RegExp(v.pattern)
        if (!re.test(str)) return { key: 'pattern' }
      } catch {
        // ignore invalid user regex
      }
    }
  }

  if (question.type === 'number' || question.type === 'rating' || question.type === 'nps') {
    const num = toNumeric(value)
    if (num !== null) {
      if (v.minValue !== undefined && num < v.minValue) {
        return { key: 'minValue', params: { n: v.minValue } }
      }
      if (v.maxValue !== undefined && num > v.maxValue) {
        return { key: 'maxValue', params: { n: v.maxValue } }
      }
    }
  }

  if (question.type === 'multi_choice') {
    const list = Array.isArray(value) ? value : []
    if (v.minSelect !== undefined && list.length < v.minSelect) {
      return { key: 'minSelect', params: { n: v.minSelect } }
    }
    if (v.maxSelect !== undefined && list.length > v.maxSelect) {
      return { key: 'maxSelect', params: { n: v.maxSelect } }
    }
  }

  if (question.type === 'matrix_single' || question.type === 'matrix_scale') {
    if (question.required) {
      const { rows } = extractMatrixAxes(question)
      const map = (value && typeof value === 'object' ? value : {}) as Record<string, unknown>
      const allAnswered = rows.every((row) => !isEmptyValue(map[row.label] ?? map[row.optionId]))
      if (!allAnswered) {
        return { key: 'matrixIncomplete' }
      }
    }
  }

  return null
}

export function sanitizeStandaloneAnswers(
  raw: Record<string, unknown>,
): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const [key, val] of Object.entries(raw)) {
    if (val === '__other__') {
      continue
    }
    if (Array.isArray(val)) {
      const cleaned = val.filter((item) => item !== '__other__')
      out[key] = cleaned
      continue
    }
    out[key] = val
  }
  return out
}

export function buildPageZodSchema(
  questions: FormQuestion[],
  translateFailure: (failure: ValidationFailure) => string,
) {
  return z.record(z.string(), z.unknown()).superRefine((values, ctx) => {
    for (const q of questions) {
      if (q.type === 'section_divider') continue
      const rawVal = values[q.questionId]

      // Explicit check when "Other" option is toggled on without entering custom text
      if (q.type === 'single_choice' && rawVal === '__other__') {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: [q.questionId],
          message: translateFailure({ key: 'otherRequired' }),
        })
        continue
      }
      if (
        q.type === 'multi_choice' &&
        Array.isArray(rawVal) &&
        rawVal.some((item) => item === '__other__')
      ) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: [q.questionId],
          message: translateFailure({ key: 'otherRequired' }),
        })
        continue
      }

      const normalizedVal =
        rawVal === '__other__'
          ? ''
          : Array.isArray(rawVal)
            ? rawVal.filter((item) => item !== '__other__')
            : rawVal

      const failure = validateQuestionAnswer(q, normalizedVal)
      if (failure) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: [q.questionId],
          message: translateFailure(failure),
        })
      }
    }
  })
}

export function extractPrefillAnswers(
  def: Pick<FormDefinition, 'questions'>,
  searchParams: URLSearchParams,
): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const q of def.questions ?? []) {
    const key = q.defaultPrefillKey?.trim()
    if (!key) continue
    const raw = searchParams.get(`prefill_${key}`)
    if (raw === null) continue
    if (q.type === 'number' || q.type === 'rating' || q.type === 'nps') {
      const n = Number(raw)
      if (Number.isFinite(n)) out[q.questionId] = n
    } else if (q.type === 'multi_choice' || q.type === 'person_dept') {
      out[q.questionId] = raw
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
    } else {
      out[q.questionId] = raw
    }
  }
  return out
}
