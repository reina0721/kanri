import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertCircle, BookOpenCheck, Loader2, Plus, RefreshCw, Save, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { publicSiteConfigQuery } from '@/lib/site-config'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

interface QuizDraftItem {
  questionId: string
  prompt: string
  options: string[]
  correctIndex: number
  active: boolean
}

export function RegistrationTab({ canWrite }: { canWrite: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [modeDraft, setModeDraft] = useState<'open' | 'invite_only' | 'quiz_pass' | 'closed' | null>(
    null,
  )
  const [quizDraft, setQuizDraft] = useState<QuizDraftItem[] | null>(null)

  const policyQ = useQuery({
    queryKey: ['admin-registration-policy'],
    queryFn: () => adminAPI.getRegistrationPolicy(),
  })

  const quizQ = useQuery({
    queryKey: ['admin-entrance-quiz'],
    queryFn: () => adminAPI.getEntranceQuiz(),
  })

  const currentMode = (modeDraft ?? policyQ.data?.mode ?? 'invite_only') as
    | 'open'
    | 'invite_only'
    | 'quiz_pass'
    | 'closed'

  const effectiveQuiz: QuizDraftItem[] =
    quizDraft ??
    (quizQ.data ?? []).map((q, idx) => ({
      questionId: q.questionId || `q_${idx + 1}`,
      prompt: q.prompt,
      options: q.options.length >= 2 ? q.options : ['', ''],
      correctIndex: q.correctIndex ?? 0,
      active: q.active ?? true,
    }))

  const savePolicyMut = useMutation({
    mutationFn: () => adminAPI.updateRegistrationPolicy(currentMode),
    onSuccess: (res) => {
      qc.setQueryData(['admin-registration-policy'], res)
      setModeDraft(null)
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
      toast.success(t('identity.registrationPolicySaved'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const saveQuizMut = useMutation({
    mutationFn: () => adminAPI.updateEntranceQuizBank(effectiveQuiz),
    onSuccess: () => {
      setQuizDraft(null)
      toast.success(t('identity.quizSaved'))
      void qc.invalidateQueries({ queryKey: ['admin-entrance-quiz'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const addQuestion = () => {
    setQuizDraft([
      ...effectiveQuiz,
      {
        questionId: `q_${Date.now()}`,
        prompt: '',
        options: ['', '', '', ''],
        correctIndex: 0,
        active: true,
      },
    ])
  }

  const updateQuestion = (idx: number, patch: Partial<QuizDraftItem>) => {
    const next = effectiveQuiz.map((q, i) => (i === idx ? { ...q, ...patch } : q))
    setQuizDraft(next)
  }

  const removeQuestion = (idx: number) => {
    setQuizDraft(effectiveQuiz.filter((_, i) => i !== idx))
  }

  return (
    <div className='space-y-4'>
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('identity.regPolicyTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('identity.regPolicyDesc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-3'>
          {policyQ.isError && (
            <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive'>
              <div className='flex items-center gap-2'>
                <AlertCircle className='size-4 shrink-0' />
                <span>{parseAdminError(policyQ.error).message}</span>
              </div>
              <Button type='button' size='sm' variant='outline' onClick={() => void policyQ.refetch()}>
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.retry')}
              </Button>
            </div>
          )}
          <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
            {(
              [
                {
                  mode: 'open' as const,
                  label: t('identity.regMode_open'),
                  hint: t('identity.regModeHint_open'),
                },
                {
                  mode: 'invite_only' as const,
                  label: t('identity.regMode_invite_only'),
                  hint: t('identity.regModeHint_invite_only'),
                },
                {
                  mode: 'quiz_pass' as const,
                  label: t('identity.regMode_quiz_pass'),
                  hint: t('identity.regModeHint_quiz_pass'),
                },
                {
                  mode: 'closed' as const,
                  label: t('identity.regMode_closed'),
                  hint: t('identity.regModeHint_closed'),
                },
              ]
            ).map(({ mode, label, hint }) => (
              <button
                key={mode}
                type='button'
                disabled={!canWrite || policyQ.isLoading || policyQ.isError || !policyQ.data}
                onClick={() => setModeDraft(mode)}
                className={`rounded-lg border p-3 text-left transition-colors ${
                  currentMode === mode
                    ? 'border-primary bg-primary/5 ring-1 ring-primary'
                    : 'hover:bg-muted/40'
                }`}
                data-testid={`identity-reg-mode-${mode}`}
              >
                <div className='text-xs font-semibold'>{label}</div>
                <p className='mt-1 text-[11px] text-muted-foreground'>{hint}</p>
              </button>
            ))}
          </div>

          {canWrite && (
            <div className='flex justify-end'>
              <Button
                type='button'
                size='sm'
                disabled={savePolicyMut.isPending || policyQ.isLoading || policyQ.isError || !policyQ.data}
                onClick={() => savePolicyMut.mutate()}
                data-testid='identity-save-reg-policy-btn'
              >
                {savePolicyMut.isPending ? (
                  <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                ) : (
                  <Save className='mr-1.5 size-3.5' />
                )}
                {t('common.save')}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <BookOpenCheck className='size-4 text-primary' />
              <span>{t('identity.quizTitle')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>{t('identity.quizDesc')}</CardDescription>
          </div>
          {canWrite && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={quizQ.isLoading || quizQ.isError || !quizQ.data}
              onClick={addQuestion}
            >
              <Plus className='mr-1.5 size-3.5' />
              {t('identity.addQuestionBtn')}
            </Button>
          )}
        </CardHeader>
        <CardContent className='space-y-4'>
          {quizQ.isError && (
            <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive'>
              <div className='flex items-center gap-2'>
                <AlertCircle className='size-4 shrink-0' />
                <span>{parseAdminError(quizQ.error).message}</span>
              </div>
              <Button type='button' size='sm' variant='outline' onClick={() => void quizQ.refetch()}>
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.retry')}
              </Button>
            </div>
          )}
          {effectiveQuiz.length === 0 ? (
            <p className='py-6 text-center text-xs text-muted-foreground'>
              {t('identity.quizEmpty')}
            </p>
          ) : (
            effectiveQuiz.map((q, idx) => (
              <div key={q.questionId} className='space-y-3 rounded-lg border p-3'>
                <div className='flex items-center justify-between gap-2'>
                  <span className='font-mono text-xs text-muted-foreground'>
                    #{idx + 1} · {q.questionId}
                  </span>
                  <div className='flex items-center gap-3'>
                    <label className='flex items-center gap-1.5 text-xs'>
                      <Switch
                        disabled={!canWrite || quizQ.isLoading || quizQ.isError || !quizQ.data}
                        checked={q.active}
                        onCheckedChange={(v) => updateQuestion(idx, { active: v })}
                      />
                      <span>{t('identity.enabled')}</span>
                    </label>
                    {canWrite && (
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-7 text-destructive'
                        onClick={() => removeQuestion(idx)}
                      >
                        <Trash2 className='size-3.5' />
                      </Button>
                    )}
                  </div>
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.questionPrompt')}</Label>
                  <Input
                    disabled={!canWrite || quizQ.isLoading || quizQ.isError || !quizQ.data}
                    value={q.prompt}
                    onChange={(e) => updateQuestion(idx, { prompt: e.target.value })}
                    placeholder={t('identity.questionPromptPlaceholder')}
                  />
                </div>
                <div className='grid gap-2 sm:grid-cols-2'>
                  {q.options.map((opt, oi) => (
                    <div key={oi} className='flex items-center gap-2'>
                      <input
                        type='radio'
                        name={`correct-${q.questionId}`}
                        disabled={!canWrite || quizQ.isLoading || quizQ.isError || !quizQ.data}
                        checked={q.correctIndex === oi}
                        onChange={() => updateQuestion(idx, { correctIndex: oi })}
                        aria-label={`Option ${oi + 1}`}
                      />
                      <Input
                        disabled={!canWrite || quizQ.isLoading || quizQ.isError || !quizQ.data}
                        value={opt}
                        onChange={(e) => {
                          const nextOpts = [...q.options]
                          nextOpts[oi] = e.target.value
                          updateQuestion(idx, { options: nextOpts })
                        }}
                        placeholder={`${t('identity.optionLabel')} ${oi + 1}`}
                        className='h-8 text-xs'
                      />
                    </div>
                  ))}
                </div>
              </div>
            ))
          )}

          {canWrite && (effectiveQuiz.length > 0 || quizDraft !== null) && (
            <div className='flex justify-end'>
              <Button
                type='button'
                size='sm'
                disabled={saveQuizMut.isPending || quizQ.isLoading || quizQ.isError || !quizQ.data}
                onClick={() => saveQuizMut.mutate()}
                data-testid='identity-save-quiz-btn'
              >
                {saveQuizMut.isPending ? (
                  <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                ) : (
                  <Save className='mr-1.5 size-3.5' />
                )}
                {t('identity.saveQuizBtn')}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
