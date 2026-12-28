'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Check,
  Eraser,
  FileUp,
  Loader2,
  Paperclip,
  PenLine,
  Plus,
  Star,
  User,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { feedbackAPI, mapApiError } from '@/lib/api'
import { cn, formatBytes } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { issueFormGuestUploadGrant, uploadGuestFormAttachment } from '../api'
import '../i18n'
import {
  extractMatrixAxes,
  type AttachmentAnswerItem,
  type FormQuestion,
} from './types'

export interface QuestionControlProps {
  question: FormQuestion
  value: unknown
  onChange: (value: unknown) => void
  onBlur?: () => void
  disabled?: boolean
  compact?: boolean
  /** When set, attachment uploads call POST /api/v1/forms/public/{shareToken}/upload-grant + /attachments (guest CAS flow). */
  publicShareToken?: string
  /** Unlocked password forwarded to guest upload grant & attachment upload endpoints. */
  publicPassword?: string
  /** When true, attachment uploads are simulated in memory without calling backend endpoints. */
  dryRun?: boolean
  /** Marks the control as invalid for aria-invalid focus & accessibility. */
  invalid?: boolean
  accentHex?: string
  errorText?: string | null
}

function SignaturePad({
  value,
  onChange,
  disabled,
}: {
  value: string
  onChange: (val: string) => void
  disabled?: boolean
}) {
  const { t } = useTranslation('kanri')
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const drawingRef = useRef(false)
  const lastPointRef = useRef<{ x: number; y: number } | null>(null)
  const [hasStroke, setHasStroke] = useState(Boolean(value))

  useEffect(() => {
    setHasStroke(Boolean(value))
    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    const rect = canvas.getBoundingClientRect()
    const w = Math.max(260, Math.floor(rect.width || 420))
    const h = 132
    if (canvas.width !== w * dpr || canvas.height !== h * dpr) {
      canvas.width = w * dpr
      canvas.height = h * dpr
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    }
    ctx.clearRect(0, 0, w, h)
    if (value && value.startsWith('data:image/')) {
      const img = new Image()
      img.onload = () => {
        ctx.clearRect(0, 0, w, h)
        ctx.drawImage(img, 0, 0, w, h)
      }
      img.src = value
    }
  }, [value])

  const getPos = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    return {
      x: e.clientX - rect.left,
      y: e.clientY - rect.top,
    }
  }

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (disabled) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drawingRef.current = true
    lastPointRef.current = getPos(e)
  }

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!drawingRef.current || disabled) return
    const canvas = canvasRef.current
    const ctx = canvas?.getContext('2d')
    const prev = lastPointRef.current
    if (!canvas || !ctx || !prev) return
    const next = getPos(e)
    ctx.strokeStyle = document.documentElement.classList.contains('dark') ? '#f3f4f6' : '#111827'
    ctx.lineWidth = 2.2
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    ctx.beginPath()
    ctx.moveTo(prev.x, prev.y)
    ctx.lineTo(next.x, next.y)
    ctx.stroke()
    lastPointRef.current = next
    setHasStroke(true)
  }

  const finishStroke = () => {
    if (!drawingRef.current) return
    drawingRef.current = false
    lastPointRef.current = null
    const canvas = canvasRef.current
    if (canvas) {
      try {
        onChange(canvas.toDataURL('image/png'))
      } catch {
        // ignore canvas taint errors
      }
    }
  }

  const handleClear = () => {
    const canvas = canvasRef.current
    const ctx = canvas?.getContext('2d')
    if (canvas && ctx) {
      ctx.clearRect(0, 0, canvas.width, canvas.height)
    }
    setHasStroke(false)
    onChange('')
  }

  return (
    <div className="space-y-2">
      <div className="relative overflow-hidden rounded-xl border border-dashed border-input bg-muted/20">
        <canvas
          ref={canvasRef}
          className={cn(
            'block h-[132px] w-full touch-none',
            disabled ? 'cursor-not-allowed opacity-60' : 'cursor-crosshair',
          )}
          onPointerDown={handlePointerDown}
          onPointerMove={handlePointerMove}
          onPointerUp={finishStroke}
          onPointerCancel={finishStroke}
        />
        {!hasStroke && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-1.5 text-xs text-muted-foreground">
            <PenLine className="size-3.5" />
            <span>{t('fbmForms.stage.signatureHint')}</span>
          </div>
        )}
      </div>
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span className="inline-flex items-center gap-1">
          {hasStroke && <Check className="size-3.5 text-emerald-600" />}
          {hasStroke ? t('fbmForms.stage.signatureSigned') : ''}
        </span>
        {!disabled && hasStroke && (
          <Button type="button" variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={handleClear}>
            <Eraser className="size-3.5" />
            {t('fbmForms.stage.signatureClear')}
          </Button>
        )}
      </div>
    </div>
  )
}

function CascadeSelector({
  options,
  value,
  onChange,
  disabled,
}: {
  options: Array<{ optionId: string; label: string }>
  value: string
  onChange: (val: string) => void
  disabled?: boolean
}) {
  const { t } = useTranslation('kanri')

  const paths = useMemo(
    () =>
      options
        .map((o) =>
          o.label
            .split('/')
            .map((s) => s.trim())
            .filter(Boolean),
        )
        .filter((parts) => parts.length > 0),
    [options],
  )

  const maxDepth = useMemo(
    () => Math.max(1, ...paths.map((p) => p.length)),
    [paths],
  )

  const selectedParts = useMemo(
    () =>
      value
        ? value
            .split('/')
            .map((s) => s.trim())
            .filter(Boolean)
        : [],
    [value],
  )

  const levelChoices = useCallback(
    (level: number): string[] => {
      const set = new Set<string>()
      for (const p of paths) {
        let prefixMatch = true
        for (let i = 0; i < level; i += 1) {
          if (p[i] !== selectedParts[i]) {
            prefixMatch = false
            break
          }
        }
        if (prefixMatch && p[level]) {
          set.add(p[level])
        }
      }
      return Array.from(set)
    },
    [paths, selectedParts],
  )

  return (
    <div className="grid gap-2 sm:grid-cols-3">
      {Array.from({ length: maxDepth }).map((_, level) => {
        const choices = levelChoices(level)
        if (level > 0 && !selectedParts[level - 1]) return null
        if (choices.length === 0) return null
        const currentVal = selectedParts[level] ?? ''
        return (
          <div key={level} className="space-y-1">
            <span className="text-[11px] font-medium text-muted-foreground">
              {t('fbmForms.stage.cascadeLevel', { level: level + 1 })}
            </span>
            <Select
              value={currentVal}
              disabled={disabled}
              onValueChange={(picked) => {
                const next = [...selectedParts.slice(0, level), picked]
                onChange(next.join(' / '))
              }}
            >
              <SelectTrigger>
                <SelectValue placeholder={t('fbmForms.stage.cascadePlaceholder')} />
              </SelectTrigger>
              <SelectContent>
                {choices.map((choice) => (
                  <SelectItem key={choice} value={choice}>
                    {choice}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )
      })}
    </div>
  )
}

function AttachmentField({
  question,
  value,
  onChange,
  disabled,
  publicShareToken,
  publicPassword,
  dryRun,
}: {
  question: FormQuestion
  value: AttachmentAnswerItem[]
  onChange: (items: AttachmentAnswerItem[]) => void
  disabled?: boolean
  publicShareToken?: string
  publicPassword?: string
  dryRun?: boolean
}) {
  const { t } = useTranslation('kanri')
  const inputRef = useRef<HTMLInputElement | null>(null)
  const [uploading, setUploading] = useState(false)
  const maxFiles = question.validation?.maxFilesCount ?? 3
  const maxBytes = question.validation?.maxFileBytes ?? 10 * 1024 * 1024
  const maxMb = Math.max(1, Math.round(maxBytes / (1024 * 1024)))

  const handleFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0 || disabled) return
    const files = Array.from(fileList).slice(0, Math.max(0, maxFiles - value.length))
    if (files.length === 0) return

    setUploading(true)
    try {
      const nextItems: AttachmentAnswerItem[] = [...value]
      for (const file of files) {
        if (file.size > maxBytes) {
          toast.error(`${file.name} > ${maxMb} MB`)
          continue
        }
        if (dryRun) {
          nextItems.push({
            name: file.name,
            sizeBytes: file.size,
            mimeType: file.type || 'application/octet-stream',
            sha256: `preview_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`,
          })
        } else if (publicShareToken) {
          // Guest CAS attachment upload grant + real byte upload flow
          const grant = await issueFormGuestUploadGrant(
            publicShareToken,
            question.questionId,
            publicPassword,
          )
          const uploaded = await uploadGuestFormAttachment(
            publicShareToken,
            grant.token,
            file,
            publicPassword,
          )
          nextItems.push({
            name: uploaded.name || file.name,
            sizeBytes: uploaded.sizeBytes || file.size,
            mimeType: uploaded.mimeType || file.type || 'application/octet-stream',
            sha256: uploaded.sha256,
            grantToken: uploaded.grantToken || grant.token,
          })
        } else {
          const uploaded = await feedbackAPI.uploadBlobQuick(file)
          nextItems.push({
            name: file.name,
            sizeBytes: uploaded.sizeBytes,
            mimeType: uploaded.mimeType,
            sha256: uploaded.sha256,
          })
        }
      }
      onChange(nextItems)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setUploading(false)
    }
  }

  return (
    <div className="space-y-2.5">
      <input
        ref={inputRef}
        type="file"
        multiple={maxFiles > 1}
        className="hidden"
        disabled={disabled || uploading}
        onChange={(e) => {
          void handleFiles(e.target.files)
          e.target.value = ''
        }}
      />
      <button
        type="button"
        disabled={disabled || uploading || value.length >= maxFiles}
        onClick={() => inputRef.current?.click()}
        onDragOver={(e) => {
          if (!disabled) e.preventDefault()
        }}
        onDrop={(e) => {
          if (disabled) return
          e.preventDefault()
          void handleFiles(e.dataTransfer.files)
        }}
        className={cn(
          'flex w-full flex-col items-center justify-center gap-1.5 rounded-xl border border-dashed border-input bg-muted/20 px-4 py-5 text-center transition-colors',
          !disabled && 'hover:border-primary/60 hover:bg-primary/5 cursor-pointer',
          (disabled || value.length >= maxFiles) && 'cursor-not-allowed opacity-60',
        )}
      >
        {uploading ? (
          <Loader2 className="size-5 animate-spin text-primary" />
        ) : (
          <FileUp className="size-5 text-muted-foreground" />
        )}
        <span className="text-xs font-medium text-foreground">
          {uploading ? t('fbmForms.stage.uploading') : t('fbmForms.stage.uploadHint')}
        </span>
        <span className="text-[11px] text-muted-foreground">
          {t('fbmForms.stage.uploadMaxHint', { count: maxFiles, mb: maxMb })}
        </span>
      </button>

      {value.length > 0 && (
        <div className="space-y-1.5">
          {value.map((item, idx) => (
            <div
              key={`${item.name}-${idx}`}
              className="flex items-center gap-2 rounded-lg border bg-card px-3 py-2 text-xs"
            >
              <Paperclip className="size-3.5 shrink-0 text-primary" />
              <span className="min-w-0 flex-1 truncate font-medium">{item.name}</span>
              <span className="tabular-nums text-[11px] text-muted-foreground">
                {formatBytes(item.sizeBytes)}
              </span>
              {!disabled && (
                <button
                  type="button"
                  onClick={() => onChange(value.filter((_, i) => i !== idx))}
                  className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-destructive"
                  aria-label={t('fbmForms.stage.removeFile')}
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function PersonDeptInput({
  question,
  value,
  onChange,
  disabled,
}: {
  question: FormQuestion
  value: string[]
  onChange: (next: string[]) => void
  disabled?: boolean
}) {
  const { t } = useTranslation('kanri')
  const [draft, setDraft] = useState('')
  const composingRef = useRef(false)
  const presets = (question.options ?? []).map((o) => o.label).filter(Boolean)

  const addItem = (raw: string) => {
    const clean = raw.trim()
    if (!clean || value.includes(clean)) return
    onChange([...value, clean])
    setDraft('')
  }

  return (
    <div className="space-y-2.5">
      <div className="flex gap-2">
        <Input
          value={draft}
          disabled={disabled}
          placeholder={question.placeholder || t('fbmForms.stage.personPlaceholder')}
          onChange={(e) => setDraft(e.target.value)}
          onCompositionStart={() => {
            composingRef.current = true
          }}
          onCompositionEnd={() => {
            composingRef.current = false
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !composingRef.current && !e.nativeEvent.isComposing && e.keyCode !== 229) {
              e.preventDefault()
              addItem(draft)
            }
          }}
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={disabled || !draft.trim()}
          onClick={() => addItem(draft)}
          className="h-9 shrink-0 gap-1"
        >
          <Plus className="size-3.5" />
          {t('fbmForms.stage.addTagBtn')}
        </Button>
      </div>

      {value.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {value.map((person) => (
            <span
              key={person}
              className="inline-flex items-center gap-1 rounded-full bg-primary/10 px-2.5 py-1 text-xs font-medium text-primary"
            >
              <User className="size-3" />
              <span>{person}</span>
              {!disabled && (
                <button
                  type="button"
                  onClick={() => onChange(value.filter((v) => v !== person))}
                  className="rounded-full p-0.5 hover:bg-primary/20"
                >
                  <X className="size-3" />
                </button>
              )}
            </span>
          ))}
        </div>
      )}

      {presets.length > 0 && !disabled && (
        <div className="flex flex-wrap gap-1.5">
          {presets.map((preset) => {
            const active = value.includes(preset)
            return (
              <button
                key={preset}
                type="button"
                onClick={() =>
                  active ? onChange(value.filter((v) => v !== preset)) : addItem(preset)
                }
                className={cn(
                  'rounded-full border px-2.5 py-0.5 text-[11px] transition-colors cursor-pointer',
                  active
                    ? 'border-primary bg-primary/10 text-primary'
                    : 'border-border bg-muted/30 text-muted-foreground hover:border-primary/40 hover:text-foreground',
                )}
              >
                + {preset}
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}

export function QuestionControl({
  question,
  value,
  onChange,
  onBlur,
  disabled,
  compact,
  publicShareToken,
  publicPassword,
  dryRun,
  invalid,
  accentHex,
  errorText,
}: QuestionControlProps) {
  const { t } = useTranslation('kanri')
  const [hoverStar, setHoverStar] = useState<number | null>(null)
  const [otherDraft, setOtherDraft] = useState('')
  const isInvalid = Boolean(invalid || errorText)

  const accentStyle = accentHex ? { borderColor: accentHex } : undefined

  if (question.type === 'section_divider') {
    return (
      <div className="border-t border-border pt-3">
        <h3 className="text-base font-semibold text-foreground">{question.title}</h3>
        {question.description && (
          <p className="mt-1 text-xs text-muted-foreground">{question.description}</p>
        )}
      </div>
    )
  }

  const renderControl = () => {
    switch (question.type) {
      case 'short_text':
        return (
          <Input
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            placeholder={question.placeholder || t('fbmForms.palette.types.short_text')}
            disabled={disabled}
            maxLength={question.validation?.maxLength}
          />
        )

      case 'long_text':
        return (
          <Textarea
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            placeholder={question.placeholder || t('fbmForms.palette.types.long_text')}
            disabled={disabled}
            rows={compact ? 3 : 4}
            maxLength={question.validation?.maxLength}
          />
        )

      case 'number':
        return (
          <Input
            type="number"
            value={value === undefined || value === null ? '' : String(value)}
            onChange={(e) => {
              const raw = e.target.value
              onChange(raw === '' ? '' : Number(raw))
            }}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            min={question.validation?.minValue}
            max={question.validation?.maxValue}
            placeholder={question.placeholder || '0'}
            disabled={disabled}
            className="tabular-nums"
          />
        )

      case 'email':
        return (
          <Input
            type="email"
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            placeholder={question.placeholder || 'name@company.com'}
            disabled={disabled}
          />
        )

      case 'phone':
        return (
          <Input
            type="tel"
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            placeholder={question.placeholder || '+86 138 0000 0000'}
            disabled={disabled}
          />
        )

      case 'url':
        return (
          <Input
            type="url"
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            placeholder={question.placeholder || 'https://example.com'}
            disabled={disabled}
          />
        )

      case 'datetime':
        return (
          <Input
            type="datetime-local"
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={isInvalid || undefined}
            disabled={disabled}
            className="tabular-nums"
          />
        )

      case 'single_choice': {
        const opts = question.options ?? []
        const strVal = typeof value === 'string' ? value : ''
        const regularLabels = new Set(opts.filter((o) => !o.isOther).map((o) => o.label))
        const hasOtherOption = opts.some((o) => o.isOther)
        const isOtherSelected =
          hasOtherOption && (strVal === '__other__' || (strVal !== '' && !regularLabels.has(strVal)))

        return (
          <div className="space-y-2">
            {opts.map((opt) => {
              const selected = opt.isOther ? isOtherSelected : strVal === opt.label
              return (
                <div key={opt.optionId} className="space-y-1.5">
                  <button
                    type="button"
                    disabled={disabled}
                    onClick={() => {
                      if (opt.isOther) {
                        onChange(otherDraft.trim() || '__other__')
                      } else {
                        onChange(opt.label)
                      }
                    }}
                    className={cn(
                      'flex w-full items-center gap-2.5 rounded-xl border px-3.5 py-2.5 text-left text-sm transition-all cursor-pointer',
                      selected
                        ? 'border-primary bg-primary/5 font-medium text-foreground shadow-2xs'
                        : 'border-border bg-card text-foreground/90 hover:border-primary/40 hover:bg-muted/30',
                      disabled && 'cursor-not-allowed opacity-60',
                    )}
                    style={selected ? accentStyle : undefined}
                  >
                    <span
                      className={cn(
                        'flex size-4 shrink-0 items-center justify-center rounded-full border',
                        selected ? 'border-primary bg-primary text-primary-foreground' : 'border-input',
                      )}
                    >
                      {selected && <span className="size-1.5 rounded-full bg-current" />}
                    </span>
                    <span className="min-w-0 flex-1 break-words">
                      {opt.isOther ? opt.label || t('fbmForms.stage.otherOption') : opt.label}
                    </span>
                  </button>
                  {opt.isOther && selected && (
                    <Input
                      value={strVal === '__other__' ? otherDraft : strVal}
                      disabled={disabled}
                      placeholder={t('fbmForms.stage.otherPlaceholder')}
                      onChange={(e) => {
                        setOtherDraft(e.target.value)
                        onChange(e.target.value || '__other__')
                      }}
                      className="ml-6 w-[calc(100%-1.5rem)]"
                    />
                  )}
                </div>
              )
            })}
          </div>
        )
      }

      case 'multi_choice': {
        const opts = question.options ?? []
        const selectedArr = Array.isArray(value) ? (value as string[]) : []
        const regularLabels = new Set(opts.filter((o) => !o.isOther).map((o) => o.label))
        const currentOther = selectedArr.find((v) => !regularLabels.has(v))

        const toggleRegular = (label: string) => {
          if (selectedArr.includes(label)) {
            onChange(selectedArr.filter((item) => item !== label))
          } else {
            onChange([...selectedArr, label])
          }
        }

        const toggleOther = () => {
          if (currentOther !== undefined) {
            onChange(selectedArr.filter((v) => regularLabels.has(v)))
          } else {
            onChange([...selectedArr, otherDraft.trim() || '__other__'])
          }
        }

        return (
          <div className="space-y-2">
            {opts.map((opt) => {
              const checked = opt.isOther
                ? currentOther !== undefined
                : selectedArr.includes(opt.label)
              return (
                <div key={opt.optionId} className="space-y-1.5">
                  <label
                    className={cn(
                      'flex w-full items-center gap-2.5 rounded-xl border px-3.5 py-2.5 text-sm transition-all cursor-pointer',
                      checked
                        ? 'border-primary bg-primary/5 font-medium text-foreground'
                        : 'border-border bg-card text-foreground/90 hover:border-primary/40 hover:bg-muted/30',
                      disabled && 'cursor-not-allowed opacity-60',
                    )}
                    style={checked ? accentStyle : undefined}
                  >
                    <Checkbox
                      checked={checked}
                      disabled={disabled}
                      onCheckedChange={() =>
                        opt.isOther ? toggleOther() : toggleRegular(opt.label)
                      }
                    />
                    <span className="min-w-0 flex-1 break-words">
                      {opt.isOther ? opt.label || t('fbmForms.stage.otherOption') : opt.label}
                    </span>
                  </label>
                  {opt.isOther && checked && (
                    <Input
                      value={currentOther === '__other__' ? otherDraft : currentOther ?? ''}
                      disabled={disabled}
                      placeholder={t('fbmForms.stage.otherPlaceholder')}
                      onChange={(e) => {
                        const nextText = e.target.value
                        setOtherDraft(nextText)
                        const withoutOther = selectedArr.filter((v) => regularLabels.has(v))
                        onChange([...withoutOther, nextText || '__other__'])
                      }}
                      className="ml-6 w-[calc(100%-1.5rem)]"
                    />
                  )}
                </div>
              )
            })}
          </div>
        )
      }

      case 'dropdown': {
        const opts = question.options ?? []
        return (
          <Select
            value={typeof value === 'string' ? value : ''}
            onValueChange={(v) => onChange(v)}
            disabled={disabled}
          >
            <SelectTrigger>
              <SelectValue placeholder={question.placeholder || t('fbmForms.stage.cascadePlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {opts.map((opt) => (
                <SelectItem key={opt.optionId} value={opt.label}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )
      }

      case 'cascade':
        return (
          <CascadeSelector
            options={question.options ?? []}
            value={typeof value === 'string' ? value : ''}
            onChange={(v) => onChange(v)}
            disabled={disabled}
          />
        )

      case 'rating': {
        const maxStars = Math.min(10, Math.max(3, Math.round(question.validation?.maxValue ?? 5)))
        const current = typeof value === 'number' ? value : 0
        const shown = hoverStar ?? current
        return (
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex items-center gap-1" onMouseLeave={() => setHoverStar(null)}>
              {Array.from({ length: maxStars }).map((_, idx) => {
                const score = idx + 1
                const lit = score <= shown
                return (
                  <button
                    key={score}
                    type="button"
                    disabled={disabled}
                    onMouseEnter={() => !disabled && setHoverStar(score)}
                    onClick={() => onChange(score)}
                    aria-label={`${score} / ${maxStars}`}
                    className={cn(
                      'rounded-lg p-1.5 transition-transform active:scale-90 cursor-pointer',
                      disabled && 'cursor-not-allowed opacity-60',
                    )}
                  >
                    <Star
                      className={cn(
                        'size-6 transition-colors',
                        lit
                          ? 'fill-amber-400 text-amber-400'
                          : 'fill-transparent text-muted-foreground/40 hover:text-amber-300',
                      )}
                    />
                  </button>
                )
              })}
            </div>
            {current > 0 && (
              <span className="tabular-nums rounded-full bg-amber-500/10 px-2.5 py-0.5 text-xs font-medium text-amber-600 dark:text-amber-400">
                {t('fbmForms.stage.ratingHint', { value: current, max: maxStars })}
              </span>
            )}
          </div>
        )
      }

      case 'nps': {
        const current = typeof value === 'number' ? value : null
        return (
          <div className="space-y-2">
            <div className="grid grid-cols-11 gap-1 sm:gap-1.5">
              {Array.from({ length: 11 }).map((_, score) => {
                const selected = current === score
                const zoneClass =
                  score <= 6
                    ? selected
                      ? 'border-rose-500 bg-rose-500 text-white shadow-xs'
                      : 'border-rose-200/80 bg-rose-50/60 text-rose-700 hover:border-rose-400 dark:border-rose-900/50 dark:bg-rose-950/30 dark:text-rose-300'
                    : score <= 8
                      ? selected
                        ? 'border-amber-500 bg-amber-500 text-white shadow-xs'
                        : 'border-amber-200/80 bg-amber-50/60 text-amber-700 hover:border-amber-400 dark:border-amber-900/50 dark:bg-amber-950/30 dark:text-amber-300'
                      : selected
                        ? 'border-emerald-600 bg-emerald-600 text-white shadow-xs'
                        : 'border-emerald-200/80 bg-emerald-50/60 text-emerald-700 hover:border-emerald-400 dark:border-emerald-900/50 dark:bg-emerald-950/30 dark:text-emerald-300'

                return (
                  <button
                    key={score}
                    type="button"
                    disabled={disabled}
                    onClick={() => onChange(score)}
                    className={cn(
                      'tabular-nums flex h-9 items-center justify-center rounded-lg border text-xs font-semibold transition-all active:scale-95 cursor-pointer',
                      zoneClass,
                      disabled && 'cursor-not-allowed opacity-60',
                    )}
                  >
                    {score}
                  </button>
                )
              })}
            </div>
            <div className="flex items-center justify-between text-[11px] text-muted-foreground">
              <span>0 · {t('fbmForms.stage.npsLow')}</span>
              <span>10 · {t('fbmForms.stage.npsHigh')}</span>
            </div>
          </div>
        )
      }

      case 'matrix_single':
      case 'matrix_scale': {
        const { rows, cols } = extractMatrixAxes(question)
        const map = (value && typeof value === 'object' ? value : {}) as Record<string, string>
        const selectCell = (rowLabel: string, colLabel: string) => {
          onChange({ ...map, [rowLabel]: colLabel })
        }

        if (compact) {
          return (
            <div className="space-y-3">
              {rows.map((row) => (
                <div key={row.optionId} className="space-y-1.5 rounded-xl border bg-muted/20 p-3">
                  <div className="text-xs font-medium text-foreground">{row.label}</div>
                  <div className="flex flex-wrap gap-1.5">
                    {cols.map((col) => {
                      const active = map[row.label] === col.label
                      return (
                        <button
                          key={col.optionId}
                          type="button"
                          disabled={disabled}
                          onClick={() => selectCell(row.label, col.label)}
                          className={cn(
                            'rounded-lg border px-2.5 py-1 text-xs transition-colors cursor-pointer',
                            active
                              ? 'border-primary bg-primary text-primary-foreground'
                              : 'border-border bg-card text-foreground hover:border-primary/40',
                          )}
                        >
                          {col.label}
                        </button>
                      )
                    })}
                  </div>
                </div>
              ))}
            </div>
          )
        }

        return (
          <div className="overflow-x-auto rounded-xl border">
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-b bg-muted/40">
                  <th className="px-3 py-2.5 text-left font-medium text-muted-foreground">
                    {t('fbmForms.stage.matrixRow')}
                  </th>
                  {cols.map((col) => (
                    <th
                      key={col.optionId}
                      className="px-2 py-2.5 text-center font-medium text-muted-foreground"
                    >
                      {col.label}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y">
                {rows.map((row) => (
                  <tr key={row.optionId} className="hover:bg-muted/20">
                    <td className="px-3 py-2.5 font-medium text-foreground">{row.label}</td>
                    {cols.map((col) => {
                      const active = map[row.label] === col.label
                      return (
                        <td key={col.optionId} className="px-2 py-2.5 text-center">
                          <button
                            type="button"
                            disabled={disabled}
                            onClick={() => selectCell(row.label, col.label)}
                            aria-label={`${row.label}: ${col.label}`}
                            className={cn(
                              'mx-auto flex size-6 items-center justify-center rounded-full border transition-all cursor-pointer',
                              active
                                ? 'border-primary bg-primary text-primary-foreground shadow-2xs'
                                : 'border-input bg-background hover:border-primary/60',
                              disabled && 'cursor-not-allowed opacity-60',
                            )}
                          >
                            {question.type === 'matrix_scale' ? (
                              <span className="tabular-nums text-[10px] font-semibold">
                                {col.label}
                              </span>
                            ) : (
                              active && <span className="size-2 rounded-full bg-current" />
                            )}
                          </button>
                        </td>
                      )
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      }

      case 'person_dept':
        return (
          <PersonDeptInput
            question={question}
            value={Array.isArray(value) ? (value as string[]) : []}
            onChange={(next) => onChange(next)}
            disabled={disabled}
          />
        )

      case 'attachment':
        return (
          <AttachmentField
            question={question}
            value={Array.isArray(value) ? (value as AttachmentAnswerItem[]) : []}
            onChange={(next) => onChange(next)}
            disabled={disabled}
            publicShareToken={publicShareToken}
            publicPassword={publicPassword}
            dryRun={dryRun}
          />
        )

      case 'signature':
        return (
          <SignaturePad
            value={typeof value === 'string' ? value : ''}
            onChange={(val) => onChange(val)}
            disabled={disabled}
          />
        )

      default:
        return null
    }
  }

  return (
    <div className="space-y-1.5" data-invalid={isInvalid || undefined}>
      {renderControl()}
      {errorText && (
        <p className="text-xs font-medium text-destructive" role="alert">
          {errorText}
        </p>
      )}
    </div>
  )
}
