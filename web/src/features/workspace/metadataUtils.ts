import type { PropertyFieldDef } from '@kanri/contracts-sdk'

export function isReviewOverdue(
  nextReviewAt?: string | null,
  nowMs = Date.now(),
): boolean {
  if (!nextReviewAt) return false
  const ms = Date.parse(nextReviewAt)
  return Number.isFinite(ms) && ms < nowMs
}

export function isReviewDueSoon(
  nextReviewAt?: string | null,
  withinDays = 7,
  nowMs = Date.now(),
): boolean {
  if (!nextReviewAt) return false
  const ms = Date.parse(nextReviewAt)
  if (!Number.isFinite(ms)) return false
  const threshold = nowMs + withinDays * 86_400_000
  return ms >= nowMs && ms <= threshold
}

export function formatDateInputValue(iso?: string | null): string {
  if (!iso) return ''
  const ms = Date.parse(iso)
  if (!Number.isFinite(ms)) return ''
  return new Date(ms).toISOString().slice(0, 10)
}

export function dateInputToRfc3339(dateStr: string): string | null {
  const trimmed = dateStr.trim()
  if (!trimmed) return null
  if (!/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) return null
  return `${trimmed}T00:00:00Z`
}

export function coercePropertyValue(
  field: PropertyFieldDef,
  raw: unknown,
): unknown {
  if (raw === undefined || raw === null || raw === '') return undefined
  switch (field.type) {
    case 'number': {
      const n = Number(raw)
      return Number.isFinite(n) ? n : undefined
    }
    case 'boolean':
      return Boolean(raw)
    case 'multi_enum':
      return Array.isArray(raw) ? raw.map(String).filter(Boolean) : [String(raw)]
    default:
      return String(raw)
  }
}
