import { Input, Textarea } from '@kanri/design-system/office'
import { Star, Upload } from 'lucide-react'

export type FormQuestionType =
  | 'short_text'
  | 'long_text'
  | 'number'
  | 'email'
  | 'phone'
  | 'url'
  | 'single_choice'
  | 'multi_choice'
  | 'dropdown'
  | 'cascade'
  | 'rating'
  | 'nps'
  | 'matrix_single'
  | 'matrix_scale'
  | 'datetime'
  | 'person_dept'
  | 'attachment'
  | 'signature'
  | 'section_divider'

export interface FormQuestionOption {
  optionId: string
  label: string
  isOther?: boolean
  isCorrect?: boolean
  points?: number
}

export interface FormQuestionSpec {
  questionId: string
  pageId: string
  orderIndex: number
  type: FormQuestionType
  title: string
  description?: string
  placeholder?: string
  required?: boolean
  options?: FormQuestionOption[]
}

export interface FormControlRendererProps {
  question: FormQuestionSpec
  value: unknown
  onChange: (next: unknown) => void
  disabled?: boolean
  onRequestUpload?: (file: File) => Promise<string>
  labels: {
    selectPlaceholder: string
    uploadPrompt: string
    signaturePlaceholder: string
    npsLow: string
    npsHigh: string
  }
}

/**
 * Shared 18-control optical acrylic form field library used by both
 * standalone Forms Studio (.kform) and Bitable Form Views.
 */
export function FormControlRenderer({
  question,
  value,
  onChange,
  disabled,
  onRequestUpload,
  labels,
}: FormControlRendererProps) {
  const strVal = typeof value === 'string' ? value : ''
  const arrVal = Array.isArray(value) ? (value as string[]) : []
  const numVal = typeof value === 'number' ? value : 0

  switch (question.type) {
    case 'section_divider':
      return <hr className="my-2 border-[var(--border)]" />

    case 'long_text':
      return (
        <Textarea
          value={strVal}
          disabled={disabled}
          placeholder={question.placeholder}
          onChange={(e) => onChange(e.target.value)}
          rows={4}
        />
      )

    case 'number':
      return (
        <Input
          type="number"
          value={value === undefined || value === null ? '' : String(value)}
          disabled={disabled}
          placeholder={question.placeholder}
          onChange={(e) => onChange(e.target.value === '' ? '' : Number(e.target.value))}
          className="tabular-nums"
        />
      )

    case 'email':
      return (
        <Input
          type="email"
          value={strVal}
          disabled={disabled}
          placeholder={question.placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )

    case 'phone':
      return (
        <Input
          type="tel"
          value={strVal}
          disabled={disabled}
          placeholder={question.placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )

    case 'url':
      return (
        <Input
          type="url"
          value={strVal}
          disabled={disabled}
          placeholder={question.placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )

    case 'datetime':
      return (
        <Input
          type="datetime-local"
          value={strVal}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value)}
        />
      )

    case 'single_choice':
    case 'matrix_single':
      return (
        <div className="flex flex-col gap-2">
          {(question.options ?? []).map((opt) => {
            const active = strVal === opt.optionId
            return (
              <button
                key={opt.optionId}
                type="button"
                disabled={disabled}
                onClick={() => onChange(opt.optionId)}
                className={[
                  'kanri-tactile flex items-center gap-2.5 rounded-xl px-3.5 py-2.5 text-left text-sm transition-colors cursor-pointer',
                  active
                    ? 'bg-[var(--accent)] text-[var(--accent-foreground)] ring-1 ring-[var(--primary)]/40'
                    : 'bg-[var(--secondary)] text-[var(--foreground)] hover:bg-[var(--input)]',
                ].join(' ')}
              >
                <span
                  className={[
                    'h-4 w-4 shrink-0 rounded-full border-2',
                    active ? 'border-[var(--primary)] bg-[var(--primary)]' : 'border-[var(--muted-foreground)]/50',
                  ].join(' ')}
                />
                <span>{opt.label}</span>
              </button>
            )
          })}
        </div>
      )

    case 'multi_choice':
      return (
        <div className="flex flex-col gap-2">
          {(question.options ?? []).map((opt) => {
            const checked = arrVal.includes(opt.optionId)
            return (
              <button
                key={opt.optionId}
                type="button"
                disabled={disabled}
                onClick={() => {
                  const next = checked ? arrVal.filter((id) => id !== opt.optionId) : [...arrVal, opt.optionId]
                  onChange(next)
                }}
                className={[
                  'kanri-tactile flex items-center gap-2.5 rounded-xl px-3.5 py-2.5 text-left text-sm transition-colors cursor-pointer',
                  checked
                    ? 'bg-[var(--accent)] text-[var(--accent-foreground)] ring-1 ring-[var(--primary)]/40'
                    : 'bg-[var(--secondary)] text-[var(--foreground)] hover:bg-[var(--input)]',
                ].join(' ')}
              >
                <span
                  className={[
                    'inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-md text-[10px] font-bold',
                    checked ? 'bg-[var(--primary)] text-[var(--primary-foreground)]' : 'bg-[var(--card)] ring-1 ring-[var(--border)]',
                  ].join(' ')}
                >
                  {checked ? '✓' : ''}
                </span>
                <span>{opt.label}</span>
              </button>
            )
          })}
        </div>
      )

    case 'dropdown':
    case 'cascade':
      return (
        <select
          value={strVal}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value)}
          className="h-9 w-full rounded-xl border-0 bg-[var(--input)] px-3 text-sm text-[var(--foreground)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]"
        >
          <option value="">{labels.selectPlaceholder}</option>
          {(question.options ?? []).map((opt) => (
            <option key={opt.optionId} value={opt.optionId}>
              {opt.label}
            </option>
          ))}
        </select>
      )

    case 'rating':
    case 'matrix_scale':
      return (
        <div className="flex items-center gap-1.5">
          {[1, 2, 3, 4, 5].map((n) => (
            <button
              key={n}
              type="button"
              disabled={disabled}
              aria-label={String(n)}
              onClick={() => onChange(n)}
              className="kanri-tactile inline-flex h-9 w-9 cursor-pointer items-center justify-center rounded-xl bg-[var(--secondary)] hover:bg-[var(--accent)]"
            >
              <Star
                className={n <= numVal ? 'h-5 w-5 fill-amber-400 text-amber-400' : 'h-5 w-5 text-[var(--muted-foreground)]'}
              />
            </button>
          ))}
        </div>
      )

    case 'nps':
      return (
        <div className="space-y-1.5">
          <div className="grid grid-cols-11 gap-1">
            {Array.from({ length: 11 }, (_, n) => {
              const active = numVal === n && value !== undefined && value !== ''
              return (
                <button
                  key={n}
                  type="button"
                  disabled={disabled}
                  onClick={() => onChange(n)}
                  className={[
                    'kanri-tactile h-9 rounded-xl text-xs font-semibold tabular-nums cursor-pointer transition-colors',
                    active
                      ? 'bg-[var(--primary)] text-[var(--primary-foreground)] shadow-sm'
                      : 'bg-[var(--secondary)] text-[var(--foreground)] hover:bg-[var(--accent)]',
                  ].join(' ')}
                >
                  {n}
                </button>
              )
            })}
          </div>
          <div className="flex justify-between text-[11px] text-[var(--muted-foreground)]">
            <span>{labels.npsLow}</span>
            <span>{labels.npsHigh}</span>
          </div>
        </div>
      )

    case 'attachment':
      return (
        <label className="flex cursor-pointer flex-col items-center justify-center gap-2 rounded-2xl border-2 border-dashed border-[var(--border)] bg-[var(--secondary)]/60 p-5 text-center transition-colors hover:border-[var(--primary)]/50">
          <Upload className="h-5 w-5 text-[var(--primary)]" />
          <span className="text-xs text-[var(--muted-foreground)]">{strVal || labels.uploadPrompt}</span>
          <input
            type="file"
            disabled={disabled}
            className="hidden"
            onChange={async (e) => {
              const file = e.target.files?.[0]
              if (!file) return
              if (onRequestUpload) {
                const ref = await onRequestUpload(file)
                onChange(ref)
              } else {
                onChange(file.name)
              }
            }}
          />
        </label>
      )

    case 'signature':
      return (
        <Input
          value={strVal}
          disabled={disabled}
          placeholder={labels.signaturePlaceholder}
          onChange={(e) => onChange(e.target.value)}
          className="font-serif italic text-base h-11"
        />
      )

    case 'person_dept':
    case 'short_text':
    default:
      return (
        <Input
          value={strVal}
          disabled={disabled}
          placeholder={question.placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )
  }
}
