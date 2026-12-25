import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import {
  getPublicBitableForm,
  submitPublicBitableForm,
  type BitableField,
  type BitableFormPublicView,
  type BitableView,
} from '@/lib/api/bitable'
import { mapApiError } from '@/lib/api/errors'
import { CheckCircle2, Copy, ExternalLink, Loader2, Send } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { toast } from 'sonner'
import { getFieldOptions } from './bitableHelpers'

interface FormFieldsBodyProps {
  fields: BitableField[]
  onSubmit: (cells: Record<string, unknown>) => Promise<void>
}

function FormFieldsBody({ fields, onSubmit }: FormFieldsBodyProps) {
  const { t } = useTranslation('kanri')
  const [values, setValues] = useState<Record<string, unknown>>({})
  const [submitting, setSubmitting] = useState(false)
  const [submitted, setSubmitted] = useState(false)

  const editableFields = fields.filter((f) => f.type !== 'formula')

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSubmitting(true)
    try {
      await onSubmit(values)
      setValues({})
      setSubmitted(true)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  if (submitted) {
    return (
      <div className="flex flex-col items-center gap-3 py-10 text-center" data-testid="bitable-form-submitted">
        <CheckCircle2 className="size-10 text-emerald-500" />
        <p className="text-base font-semibold">{t('bitable.formSubmittedTitle')}</p>
        <Button type="button" variant="outline" size="sm" onClick={() => setSubmitted(false)}>
          {t('bitable.formSubmitAnother')}
        </Button>
      </div>
    )
  }

  return (
    <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
      {editableFields.map((f) => {
        const val = values[f.fieldId]
        return (
          <div key={f.fieldId} className="space-y-1.5">
            <Label>{f.name}</Label>
            {f.type === 'checkbox' ? (
              <div className="flex items-center gap-2">
                <Checkbox
                  checked={Boolean(val)}
                  onCheckedChange={(c) => setValues((prev) => ({ ...prev, [f.fieldId]: Boolean(c) }))}
                />
              </div>
            ) : f.type === 'single_select' ? (
              <select
                value={String(val ?? '')}
                onChange={(e) => setValues((prev) => ({ ...prev, [f.fieldId]: e.target.value }))}
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm"
              >
                <option value="">—</option>
                {getFieldOptions(f).map((o) => (
                  <option key={o.id} value={o.id}>
                    {o.label}
                  </option>
                ))}
              </select>
            ) : (
              <Input
                type={f.type === 'number' || f.type === 'progress' ? 'number' : f.type === 'date' ? 'date' : 'text'}
                value={String(val ?? '')}
                onChange={(e) =>
                  setValues((prev) => ({
                    ...prev,
                    [f.fieldId]:
                      f.type === 'number' || f.type === 'progress'
                        ? e.target.value === ''
                          ? null
                          : Number(e.target.value)
                        : e.target.value,
                  }))
                }
              />
            )}
          </div>
        )
      })}
      <Button type="submit" disabled={submitting} className="w-full gap-1.5">
        {submitting ? <Loader2 className="size-4 animate-spin" /> : <Send className="size-4" />}
        {t('bitable.formSubmitBtn')}
      </Button>
    </form>
  )
}

interface BitableFormViewProps {
  view: BitableView
  fields: BitableField[]
  canEdit: boolean
  onTogglePublic: (nextPublic: boolean) => Promise<void>
  onSubmitForm: (cells: Record<string, unknown>) => Promise<void>
}

export function BitableFormView({
  view,
  fields,
  canEdit,
  onTogglePublic,
  onSubmitForm,
}: BitableFormViewProps) {
  const { t } = useTranslation('kanri')
  const shareUrl = view.formToken ? `${window.location.origin}/form/${view.formToken}` : ''

  return (
    <div className="mx-auto max-w-xl space-y-4" data-testid="bitable-form-view">
      {view.formToken && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-muted/30 px-4 py-3 text-xs">
          <div className="flex items-center gap-2">
            <Switch
              checked={Boolean(view.formPublic)}
              disabled={!canEdit}
              onCheckedChange={(checked) => void onTogglePublic(Boolean(checked))}
            />
            <span className="font-medium">{t('bitable.formPublicToggle')}</span>
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 gap-1 text-xs"
              onClick={() => {
                void navigator.clipboard?.writeText(shareUrl)
                toast.success(t('common.copied'))
              }}
            >
              <Copy className="size-3" />
              {t('bitable.copyFormLink')}
            </Button>
            <a
              href={shareUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs hover:bg-muted"
            >
              <ExternalLink className="size-3" />
              {t('common.open')}
            </a>
          </div>
        </div>
      )}
      <div className="rounded-2xl border bg-card p-6 shadow-xs">
        <h2 className="mb-4 text-lg font-semibold">{view.name}</h2>
        <FormFieldsBody fields={fields} onSubmit={onSubmitForm} />
      </div>
    </div>
  )
}

export function PublicBitableFormPage() {
  const { t } = useTranslation('kanri')
  const { token } = useParams()
  const [form, setForm] = useState<BitableFormPublicView | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!token) return
    const controller = new AbortController()
    setLoading(true)
    getPublicBitableForm(token, controller.signal)
      .then((res) => {
        setForm(res)
        setError(null)
      })
      .catch((err) => {
        if (!controller.signal.aborted) {
          setError(mapApiError(err, t('common.unknownError')).message)
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [token, t])

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (error || !form || !token) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background p-6 text-center">
        <div className="max-w-md space-y-2 rounded-2xl border bg-card p-8">
          <p className="text-sm font-medium text-destructive">{error || t('common.unknownError')}</p>
        </div>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-muted/30 px-4 py-12" data-testid="public-bitable-form-page">
      <div className="mx-auto max-w-xl rounded-2xl border bg-card p-6 shadow-sm sm:p-8">
        <h1 className="text-xl font-semibold tracking-tight">{form.title}</h1>
        {form.description && (
          <p className="mt-1 text-sm text-muted-foreground">{form.description}</p>
        )}
        <div className="mt-6">
          <FormFieldsBody
            fields={form.fields}
            onSubmit={async (cells) => {
              await submitPublicBitableForm(token, cells)
              toast.success(t('bitable.formSubmittedTitle'))
            }}
          />
        </div>
      </div>
    </div>
  )
}
