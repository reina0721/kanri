import { useAppShell } from '@kanri/app-shell'
import { Button, CoverAtmosphereScope, TextField, Plus, RollingNumber, Segmented } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useEffect, useState } from 'react'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = {
  'zh-Hans': zhHans,
  'zh-Hant': zhHant,
  en,
  ja,
  ko,
}

export const FORM_QUESTION_TYPES = [
  'short_text',
  'long_text',
  'number',
  'email',
  'phone',
  'url',
  'single_choice',
  'multi_choice',
  'dropdown',
  'cascade',
  'rating',
  'nps',
  'matrix_single',
  'matrix_scale',
  'datetime',
  'person_dept',
  'attachment',
  'signature',
] as const

export type FormQuestionType = (typeof FORM_QUESTION_TYPES)[number]

export interface StudioFormQuestion {
  readonly questionId: string
  readonly type: FormQuestionType
  readonly title: string
  readonly required?: boolean
  readonly options?: readonly { readonly optionId: string; readonly label: string }[]
}

export interface FormsStudioWorkbenchProps {
  readonly formTitle: string
  readonly mode?: 'survey' | 'intake'
  readonly initialQuestions?: readonly StudioFormQuestion[]
  readonly totalSubmissions?: number
  readonly avgDurationSec?: number
  readonly npsScore?: number
}

/**
 * Pure survey/intake 3-pane acrylic workbench (quiz/exam grading removed).
 * Shares 18 acrylic controls with Bitable Form view.
 */
export function FormsStudioWorkbench({
  formTitle,
  mode = 'survey',
  initialQuestions = [],
  totalSubmissions = 0,
  avgDurationSec = 0,
  npsScore = 0,
}: FormsStudioWorkbenchProps) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const [pane, setPane] = useState<'design' | 'publish' | 'analytics'>('design')
  const [device, setDevice] = useState<'desktop' | 'mobile'>('desktop')
  const [questions, setQuestions] = useState<StudioFormQuestion[]>([...initialQuestions])

  const addQuestion = (type: FormQuestionType) => {
    setQuestions(prev => [
      ...prev,
      {
        questionId: ports.localVault.generateUUIDv7(),
        type,
        title: `${tr('forms.addQuestion')} ${prev.length + 1}`,
        required: false,
      },
    ])
  }

  return (
    <section data-testid="forms-studio-workbench" data-form-mode={mode} style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
          <h1 style={{ fontSize: 20, fontWeight: 700, margin: 0 }}>{formTitle}</h1>
          <span style={{ fontSize: 12, padding: '2px 10px', borderRadius: 999, background: 'var(--dkf-accent-soft, rgb(240 110 142 / 0.14))', color: 'var(--dkf-accent, #f06e8e)' }}>
            {mode === 'intake' ? tr('forms.mode.intake') : tr('forms.mode.survey')}
          </span>
        </div>
        <Segmented
          ariaLabel={tr('forms.tab.design')}
          value={pane}
          onValueChange={v => setPane(v as 'design' | 'publish' | 'analytics')}
          options={[
            { id: 'design', label: tr('forms.tab.design') },
            { id: 'publish', label: tr('forms.tab.publish') },
            { id: 'analytics', label: tr('forms.tab.analytics') },
          ]}
        />
      </header>

      {pane === 'design' ? (
        <div style={{ display: 'grid', gridTemplateColumns: '220px 1fr', gap: 16 }}>
          <aside style={{ display: 'flex', flexDirection: 'column', gap: 6, padding: 12, borderRadius: 16, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
            {FORM_QUESTION_TYPES.map(qt => (
              <Button key={qt} variant="tertiary" size="sm" leadingIcon={<Plus size={12} />} onClick={() => addQuestion(qt)}>
                {tr(`forms.qt.${qt}`)}
              </Button>
            ))}
          </aside>
          <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 14 }}>
            <Segmented
              ariaLabel={tr('forms.preview.desktop')}
              value={device}
              onValueChange={v => setDevice(v as 'desktop' | 'mobile')}
              options={[
                { id: 'desktop', label: tr('forms.preview.desktop') },
                { id: 'mobile', label: tr('forms.preview.mobile') },
              ]}
            />
            <div style={{ width: device === 'mobile' ? 375 : '100%', maxWidth: 680, padding: 24, borderRadius: 20, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.025))', display: 'flex', flexDirection: 'column', gap: 14 }}>
              {questions.map((q, idx) => (
                <div key={q.questionId} style={{ padding: 14, borderRadius: 14, background: 'var(--dkf-bg, #ffffff)' }}>
                  <div style={{ fontWeight: 600, fontSize: 14, marginBottom: 8 }}>{`${idx + 1}. ${q.title}`}</div>
                  <TextField value="" onValueChange={() => {}} placeholder={tr(`forms.qt.${q.type}`)} readOnly />
                </div>
              ))}
            </div>
          </div>
        </div>
      ) : pane === 'publish' ? (
        <div style={{ padding: 22, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', display: 'flex', flexDirection: 'column', gap: 12 }}>
          <strong style={{ fontSize: 15 }}>{tr('forms.tab.publish')}</strong>
          <Button variant="primary" shape="capsule" size="sm">
            {tr('forms.syncBitable')}
          </Button>
        </div>
      ) : (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 14 }}>
          <div style={{ padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
            <div style={{ fontSize: 12, opacity: 0.7 }}>{tr('forms.stats.total')}</div>
            <div style={{ fontSize: 28, fontWeight: 800 }}>
              <RollingNumber value={totalSubmissions} />
            </div>
          </div>
          <div style={{ padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
            <div style={{ fontSize: 12, opacity: 0.7 }}>{tr('forms.stats.avgDur')}</div>
            <div style={{ fontSize: 28, fontWeight: 800 }}>
              <RollingNumber value={Math.round(avgDurationSec)} />
            </div>
          </div>
          <div style={{ padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
            <div style={{ fontSize: 12, opacity: 0.7 }}>{tr('forms.stats.nps')}</div>
            <div style={{ fontSize: 28, fontWeight: 800 }}>
              <RollingNumber value={Math.round(npsScore)} />
            </div>
          </div>
        </div>
      )}
    </section>
  )
}

export interface PublicFormRespondentStageProps {
  readonly shareToken: string
  readonly title: string
  readonly questions: readonly StudioFormQuestion[]
  readonly onSubmit?: (answers: Record<string, unknown>) => Promise<void>
}

export function PublicFormRespondentStage({
  shareToken,
  title,
  questions,
  onSubmit,
}: PublicFormRespondentStageProps) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const draftKey = `form:draft:${shareToken}`
  const [answers, setAnswers] = useState<Record<string, string>>(() => {
    return ports.storage.peekJSON?.<Record<string, string>>(draftKey) ?? {}
  })
  const [submitted, setSubmitted] = useState(false)

  useEffect(() => {
    if (Object.keys(answers).length === 0) return
    void ports.storage.setJSON(draftKey, answers).catch(() => {})
  }, [answers, draftKey, ports.storage])

  return (
    <CoverAtmosphereScope>
      <main style={{ maxWidth: 680, margin: '32px auto', padding: 28, borderRadius: 24, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.03))', display: 'flex', flexDirection: 'column', gap: 18 }}>
        <h1 style={{ fontSize: 26, fontWeight: 800, margin: 0 }}>{title}</h1>
        {submitted ? (
          <div style={{ padding: 24, borderRadius: 16, background: 'var(--dkf-bg, #ffffff)', fontWeight: 600 }}>
            {tr('forms.public.submitted')}
          </div>
        ) : (
          <form
            style={{ display: 'flex', flexDirection: 'column', gap: 16 }}
            onSubmit={async e => {
              e.preventDefault()
              await onSubmit?.(answers)
              await ports.storage.remove(draftKey)
              setSubmitted(true)
            }}
          >
            {questions.map((q, idx) => (
              <div key={q.questionId} style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 16, borderRadius: 16, background: 'var(--dkf-bg, #ffffff)' }}>
                <label style={{ fontWeight: 600, fontSize: 14 }}>{`${idx + 1}. ${q.title}`}</label>
                {q.type === 'nps' ? (
                  <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                    {Array.from({ length: 11 }, (_, n) => (
                      <Button
                        key={n}
                        type="button"
                        size="sm"
                        variant={answers[q.questionId] === String(n) ? 'primary' : 'secondary'}
                        onClick={() => setAnswers(prev => ({ ...prev, [q.questionId]: String(n) }))}
                      >
                        {String(n)}
                      </Button>
                    ))}
                  </div>
                ) : (
                  <TextField
                    value={answers[q.questionId] ?? ''}
                    onValueChange={val => setAnswers(prev => ({ ...prev, [q.questionId]: val }))}
                  />
                )}
              </div>
            ))}
            <Button type="submit" variant="primary" shape="capsule">
              {tr('forms.public.submit')}
            </Button>
          </form>
        )}
      </main>
    </CoverAtmosphereScope>
  )
}
