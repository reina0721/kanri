import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertCircle,
  CheckCircle2,
  Database,
  FileText,
  FolderKanban,
  Loader2,
  Play,
  RefreshCw,
  Save,
  Sparkles,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { publicSiteConfigQuery } from '@/lib/site-config'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorTableRow } from '@/components/query-error-state'

export function AiConsolePage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) =>
    s.hasPermission('admin.ai.write', 'admin.runtimeconfig.write'),
  )

  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  const [probeResult, setProbeResult] = useState<adminAPI.AdminAIProbeResult | null>(null)
  const [reindexSpaceId, setReindexSpaceId] = useState('')
  const [reindexConfirmOpen, setReindexConfirmOpen] = useState(false)

  const aiCfgQ = useQuery({
    queryKey: ['rc-namespace', 'ai.assistant'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('ai.assistant'),
  })

  const statusQ = useQuery({
    queryKey: ['admin-ai-status'],
    queryFn: () => adminAPI.getAdminAIStatus(),
  })

  const spacesQ = useQuery({
    queryKey: ['admin-spaces-picker-ai'],
    queryFn: () => adminAPI.adminListSpaces(false),
    enabled: canWrite,
  })

  const effective = useMemo(
    () => ({ ...(aiCfgQ.data?.values ?? {}), ...(draft ?? {}) }),
    [aiCfgQ.data?.values, draft],
  )

  const aiConfigReady = Boolean(aiCfgQ.data) && !aiCfgQ.isError

  const saveCfgMut = useMutation({
    mutationFn: () => {
      if (!aiCfgQ.data) {
        return Promise.reject(new Error(t('common.loadError')))
      }
      const clampInt = (raw: unknown, fallback: number, min: number, max: number) => {
        const n = Number(raw)
        if (!Number.isFinite(n)) return fallback
        return Math.min(max, Math.max(min, Math.trunc(n)))
      }
      const payload: Record<string, unknown> = {
        ...effective,
        dailyTokenQuotaPerUser: clampInt(effective.dailyTokenQuotaPerUser, 100000, 1000, 10000000),
        maxContextChunks: clampInt(effective.maxContextChunks, 6, 1, 20),
        chunkSizeChars: clampInt(effective.chunkSizeChars, 1000, 200, 4000),
      }
      return adminAPI.putRuntimeConfigNamespace('ai.assistant', payload, t('ai.changeNote'))
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'ai.assistant'], saved)
      setDraft(null)
      toast.success(t('ai.savedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-ai-status'] })
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'ai.assistant'] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const probeMut = useMutation({
    mutationFn: () => adminAPI.probeAdminAIProviders(),
    onSuccess: (res) => {
      setProbeResult(res)
      if (res.chatOk && res.embeddingOk && res.vectorOk) {
        toast.success(t('ai.probeAllOkToast'))
      } else {
        toast.warning(t('ai.probePartialToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const reindexMut = useMutation({
    mutationFn: () => adminAPI.triggerAdminAIReindex(reindexSpaceId.trim() || undefined),
    onSuccess: (res) => {
      setReindexConfirmOpen(false)
      toast.success(
        res.queued
          ? t('ai.reindexQueuedToast', { jobId: res.jobId || 'async' })
          : t('ai.reindexCompletedToast', { count: res.indexedDocuments ?? 0 }),
      )
      void qc.invalidateQueries({ queryKey: ['admin-ai-status'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const status = statusQ.data

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='ai-console-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
              <Sparkles className='size-6 text-primary' />
              <span>{t('ai.title')}</span>
            </h1>
            <p className='text-sm text-muted-foreground'>{t('ai.subtitle')}</p>
          </div>
          {aiCfgQ.data && (
            <Badge variant='outline' className='font-mono text-xs'>
              ai.assistant · v{aiCfgQ.data.version}
            </Badge>
          )}
        </div>

        {/* Status KPI Cards */}
        <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
          <Card>
            <CardHeader className='pb-2'>
              <CardDescription className='text-xs'>{t('ai.kpiStatus')}</CardDescription>
              <CardTitle className='text-xl'>
                {statusQ.isLoading || statusQ.isError || !status
                  ? '—'
                  : status.enabled
                    ? t('identity.enabled')
                    : t('identity.disabled')}
              </CardTitle>
            </CardHeader>
            <CardContent className='text-xs text-muted-foreground'>
              {statusQ.isLoading || statusQ.isError || !status
                ? '—'
                : `${status.vectorBackend || 'embedded_hnsw'} · ${status.chatProvider || '—'}`}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className='pb-2'>
              <CardDescription className='flex items-center gap-1 text-xs'>
                <FileText className='size-3.5' />
                {t('ai.kpiIndexedDocs')}
              </CardDescription>
              <CardTitle className='font-mono text-xl tabular-nums'>
                {statusQ.isLoading || statusQ.isError || !status
                  ? '—'
                  : status.stats.indexedDocuments}
              </CardTitle>
            </CardHeader>
          </Card>

          <Card>
            <CardHeader className='pb-2'>
              <CardDescription className='flex items-center gap-1 text-xs'>
                <Database className='size-3.5' />
                {t('ai.kpiTotalChunks')}
              </CardDescription>
              <CardTitle className='font-mono text-xl tabular-nums'>
                {statusQ.isLoading || statusQ.isError || !status ? '—' : status.stats.totalChunks}
              </CardTitle>
            </CardHeader>
          </Card>

          <Card>
            <CardHeader className='pb-2'>
              <CardDescription className='flex items-center gap-1 text-xs'>
                <FolderKanban className='size-3.5' />
                {t('ai.kpiIndexedSpaces')}
              </CardDescription>
              <CardTitle className='font-mono text-xl tabular-nums'>
                {statusQ.isLoading || statusQ.isError || !status ? '—' : status.stats.indexedSpaces}
              </CardTitle>
            </CardHeader>
          </Card>
        </div>

        {/* Runtime Configuration Form */}
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>{t('ai.configTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('ai.configDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='space-y-5'>
            {aiCfgQ.isLoading ? (
              <div className='flex justify-center py-8'>
                <Loader2 className='size-6 animate-spin text-muted-foreground' />
              </div>
            ) : aiCfgQ.isError ? (
              <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive'>
                <div className='flex items-center gap-2'>
                  <AlertCircle className='size-4 shrink-0' />
                  <span>{parseAdminError(aiCfgQ.error).message}</span>
                </div>
                <Button type='button' size='sm' variant='outline' onClick={() => void aiCfgQ.refetch()}>
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.retry')}
                </Button>
              </div>
            ) : (
              <>
            {/* Feature Switches */}
            <div className='grid gap-3 md:grid-cols-2 lg:grid-cols-5'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('ai.enableMaster')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={Boolean(effective.enabled)}
                  onCheckedChange={(v) => setDraft({ ...effective, enabled: v })}
                  data-testid='ai-switch-enabled'
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('ai.semanticSearch')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={
                    effective.semanticSearchEnabled === undefined
                      ? true
                      : Boolean(effective.semanticSearchEnabled)
                  }
                  onCheckedChange={(v) => setDraft({ ...effective, semanticSearchEnabled: v })}
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('ai.ragQa')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={effective.ragEnabled === undefined ? true : Boolean(effective.ragEnabled)}
                  onCheckedChange={(v) => setDraft({ ...effective, ragEnabled: v })}
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('ai.editorAssist')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={
                    effective.editorAssistEnabled === undefined
                      ? true
                      : Boolean(effective.editorAssistEnabled)
                  }
                  onCheckedChange={(v) => setDraft({ ...effective, editorAssistEnabled: v })}
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('ai.redactPii')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={
                    effective.redactPiiBeforeLlm === undefined
                      ? true
                      : Boolean(effective.redactPiiBeforeLlm)
                  }
                  onCheckedChange={(v) => setDraft({ ...effective, redactPiiBeforeLlm: v })}
                />
              </div>
            </div>

            {/* Chat LLM & Embedding */}
            <div className='grid gap-4 lg:grid-cols-2'>
              <div className='space-y-3 rounded-lg border p-3'>
                <h3 className='text-xs font-semibold uppercase tracking-wide text-muted-foreground'>
                  {t('ai.chatSection')}
                </h3>
                <div className='grid gap-2 sm:grid-cols-2'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('ai.provider')}</Label>
                    <select
                      disabled={!canWrite}
                      value={String(effective.chatProvider ?? 'openai_compatible')}
                      onChange={(e) => setDraft({ ...effective, chatProvider: e.target.value })}
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                    >
                      <option value='openai_compatible'>
                        {t('system.runtime.enumOptions.chatProvider.openai_compatible')}
                      </option>
                      <option value='ollama'>
                        {t('system.runtime.enumOptions.chatProvider.ollama')}
                      </option>
                      <option value='vllm'>
                        {t('system.runtime.enumOptions.chatProvider.vllm')}
                      </option>
                    </select>
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('ai.model')}</Label>
                    <Input
                      disabled={!canWrite}
                      value={String(effective.chatModel ?? 'gpt-4o-mini')}
                      onChange={(e) => setDraft({ ...effective, chatModel: e.target.value })}
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('ai.baseUrl')}</Label>
                    <Input
                      disabled={!canWrite}
                      value={String(effective.chatBaseUrl ?? '')}
                      placeholder='https://api.openai.com/v1 or http://ollama:11434'
                      onChange={(e) => setDraft({ ...effective, chatBaseUrl: e.target.value })}
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('ai.apiKey')}</Label>
                    <Input
                      disabled={!canWrite}
                      type='password'
                      value={String(effective.chatApiKey ?? '')}
                      onChange={(e) => setDraft({ ...effective, chatApiKey: e.target.value })}
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                </div>
              </div>

              <div className='space-y-3 rounded-lg border p-3'>
                <h3 className='text-xs font-semibold uppercase tracking-wide text-muted-foreground'>
                  {t('ai.embeddingSection')}
                </h3>
                <div className='grid gap-2 sm:grid-cols-2'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('ai.provider')}</Label>
                    <select
                      disabled={!canWrite}
                      value={String(effective.embeddingProvider ?? 'local_hash')}
                      onChange={(e) =>
                        setDraft({ ...effective, embeddingProvider: e.target.value })
                      }
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                    >
                      <option value='local_hash'>
                        {t('system.runtime.enumOptions.embeddingProvider.local_hash')}
                      </option>
                      <option value='openai_compatible'>
                        {t('system.runtime.enumOptions.embeddingProvider.openai_compatible')}
                      </option>
                      <option value='ollama'>
                        {t('system.runtime.enumOptions.embeddingProvider.ollama')}
                      </option>
                    </select>
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('ai.model')}</Label>
                    <Input
                      disabled={!canWrite}
                      value={String(effective.embeddingModel ?? 'text-embedding-3-small')}
                      onChange={(e) => setDraft({ ...effective, embeddingModel: e.target.value })}
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('ai.baseUrl')}</Label>
                    <Input
                      disabled={!canWrite}
                      value={String(effective.embeddingBaseUrl ?? '')}
                      placeholder='https://api.openai.com/v1 or http://ollama:11434'
                      onChange={(e) =>
                        setDraft({ ...effective, embeddingBaseUrl: e.target.value })
                      }
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('ai.apiKey')}</Label>
                    <Input
                      disabled={!canWrite}
                      type='password'
                      value={String(effective.embeddingApiKey ?? '')}
                      onChange={(e) => setDraft({ ...effective, embeddingApiKey: e.target.value })}
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                </div>
              </div>
            </div>

            {/* Vector Backend & Governance */}
            <div className='grid gap-3 md:grid-cols-2 lg:grid-cols-4'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.vectorBackend')}</Label>
                <select
                  disabled={!canWrite}
                  value={String(effective.vectorBackend ?? 'embedded_hnsw')}
                  onChange={(e) => setDraft({ ...effective, vectorBackend: e.target.value })}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                >
                  <option value='embedded_hnsw'>
                    {t('system.runtime.enumOptions.vectorBackend.embedded_hnsw')}
                  </option>
                  <option value='qdrant'>
                    {t('system.runtime.enumOptions.vectorBackend.qdrant')}
                  </option>
                </select>
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.qdrantUrl')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effective.qdrantUrl ?? '')}
                  placeholder='http://qdrant:6333'
                  onChange={(e) => setDraft({ ...effective, qdrantUrl: e.target.value })}
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.qdrantCollection')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effective.qdrantCollection ?? 'kanri_chunks')}
                  onChange={(e) => setDraft({ ...effective, qdrantCollection: e.target.value })}
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.qdrantApiKey')}</Label>
                <Input
                  disabled={!canWrite}
                  type='password'
                  value={String(effective.qdrantApiKey ?? '')}
                  onChange={(e) => setDraft({ ...effective, qdrantApiKey: e.target.value })}
                  className='font-mono text-xs'
                />
              </div>
            </div>

            <div className='grid gap-3 md:grid-cols-2 lg:grid-cols-3'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.allowedCidrs')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effective.allowedCidrs ?? '')}
                  placeholder='10.0.0.0/8, 172.16.0.0/12'
                  onChange={(e) => setDraft({ ...effective, allowedCidrs: e.target.value })}
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.allowedSpaceIds')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effective.allowedSpaceIds ?? '')}
                  placeholder={t('ai.allSpacesHint')}
                  onChange={(e) => setDraft({ ...effective, allowedSpaceIds: e.target.value })}
                  className='font-mono text-xs'
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('ai.allowHttpLan')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={Boolean(effective.allowHttpForAllowedCidrs)}
                  onCheckedChange={(v) => setDraft({ ...effective, allowHttpForAllowedCidrs: v })}
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.dailyQuota')}</Label>
                <Input
                  disabled={!canWrite}
                  type='number'
                  min={1000}
                  max={10000000}
                  value={
                    effective.dailyTokenQuotaPerUser === ''
                      ? ''
                      : String(effective.dailyTokenQuotaPerUser ?? 100000)
                  }
                  onChange={(e) =>
                    setDraft({
                      ...effective,
                      dailyTokenQuotaPerUser: e.target.value === '' ? '' : Number(e.target.value),
                    })
                  }
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.maxContextChunks')}</Label>
                <Input
                  disabled={!canWrite}
                  type='number'
                  min={1}
                  max={20}
                  value={
                    effective.maxContextChunks === ''
                      ? ''
                      : String(effective.maxContextChunks ?? 6)
                  }
                  onChange={(e) =>
                    setDraft({
                      ...effective,
                      maxContextChunks: e.target.value === '' ? '' : Number(e.target.value),
                    })
                  }
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('ai.chunkSizeChars')}</Label>
                <Input
                  disabled={!canWrite}
                  type='number'
                  min={200}
                  max={4000}
                  value={
                    effective.chunkSizeChars === ''
                      ? ''
                      : String(effective.chunkSizeChars ?? 1000)
                  }
                  onChange={(e) =>
                    setDraft({
                      ...effective,
                      chunkSizeChars: e.target.value === '' ? '' : Number(e.target.value),
                    })
                  }
                  className='font-mono text-xs'
                />
              </div>
            </div>

            {canWrite && (
              <div className='flex justify-end'>
                <Button
                  type='button'
                  disabled={saveCfgMut.isPending || !aiConfigReady}
                  onClick={() => saveCfgMut.mutate()}
                  data-testid='ai-save-config-btn'
                >
                  {saveCfgMut.isPending ? (
                    <Loader2 className='mr-1.5 size-4 animate-spin' />
                  ) : (
                    <Save className='mr-1.5 size-4' />
                  )}
                  {t('common.save')}
                </Button>
              </div>
            )}
              </>
            )}
          </CardContent>
        </Card>

        {/* Live Diagnostics & Reindex */}
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>{t('ai.opsTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('ai.opsDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='flex flex-wrap items-center gap-3'>
              <Button
                type='button'
                variant='outline'
                disabled={probeMut.isPending}
                onClick={() => probeMut.mutate()}
                data-testid='ai-probe-btn'
              >
                {probeMut.isPending ? (
                  <Loader2 className='mr-1.5 size-4 animate-spin' />
                ) : (
                  <Play className='mr-1.5 size-4' />
                )}
                {t('ai.probeBtn')}
              </Button>

              {canWrite && (
                <div className='flex flex-wrap items-center gap-2'>
                  <select
                    value={reindexSpaceId}
                    onChange={(e) => setReindexSpaceId(e.target.value)}
                    aria-label={t('ai.reindexSpacePlaceholder')}
                    className='h-9 w-56 rounded-md border border-input bg-background px-2.5 text-xs'
                  >
                    <option value=''>{t('shares.allSpaces')}</option>
                    {(spacesQ.data ?? []).map((sp) => (
                      <option key={sp.spaceId} value={sp.spaceId}>
                        {sp.name} ({sp.slug})
                      </option>
                    ))}
                  </select>
                  <Button
                    type='button'
                    disabled={reindexMut.isPending}
                    onClick={() => {
                      if (reindexSpaceId.trim()) {
                        reindexMut.mutate()
                      } else {
                        setReindexConfirmOpen(true)
                      }
                    }}
                    data-testid='ai-reindex-btn'
                  >
                    {reindexMut.isPending ? (
                      <Loader2 className='mr-1.5 size-4 animate-spin' />
                    ) : (
                      <RefreshCw className='mr-1.5 size-4' />
                    )}
                    {t('ai.reindexBtn')}
                  </Button>
                </div>
              )}
            </div>

            {probeResult && (
              <div
                className='grid gap-3 rounded-lg border p-3 text-xs sm:grid-cols-3'
                data-testid='ai-probe-result'
              >
                {(
                  [
                    [t('ai.chatSection'), probeResult.chatOk, probeResult.chatError],
                    [t('ai.embeddingSection'), probeResult.embeddingOk, probeResult.embeddingError],
                    [t('ai.vectorBackend'), probeResult.vectorOk, probeResult.vectorError],
                  ] as const
                ).map(([label, ok, err]) => (
                  <div key={label} className='flex items-center gap-2 rounded border p-2'>
                    {ok ? (
                      <CheckCircle2 className='size-4 shrink-0 text-emerald-600' />
                    ) : (
                      <XCircle className='size-4 shrink-0 text-destructive' />
                    )}
                    <div className='min-w-0'>
                      <div className='font-medium'>{label}</div>
                      <div
                        className='break-words text-[11px] text-muted-foreground tabular-nums'
                        title={ok ? undefined : err || t('common.error')}
                      >
                        {ok ? `OK (${probeResult.latencyMs} ms)` : err || t('common.error')}
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        {/* Daily Token Usage Table */}
        <Card>
          <CardHeader className='flex flex-row items-center justify-between pb-3'>
            <div>
              <CardTitle className='text-base'>{t('ai.usageTitle')}</CardTitle>
              <CardDescription className='text-xs'>{t('ai.usageDesc')}</CardDescription>
            </div>
            <Button type='button' size='sm' variant='outline' onClick={() => void statusQ.refetch()}>
              <RefreshCw className='mr-1.5 size-3.5' />
              {t('common.refresh')}
            </Button>
          </CardHeader>
          <CardContent>
            <div className='rounded-md border'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('ai.colAccountId')}</TableHead>
                    <TableHead>{t('ai.colDay')}</TableHead>
                    <TableHead>{t('ai.colRequests')}</TableHead>
                    <TableHead>{t('ai.colPromptTokens')}</TableHead>
                    <TableHead>{t('ai.colCompletionTokens')}</TableHead>
                    <TableHead>{t('ai.colTotalTokens')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {statusQ.isError ? (
                    <QueryErrorTableRow
                      colSpan={6}
                      error={statusQ.error}
                      onRetry={() => void statusQ.refetch()}
                      isRetrying={statusQ.isFetching}
                      testId='ai-usage-error'
                    />
                  ) : (status?.todayUsage ?? []).length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className='py-6 text-center text-xs text-muted-foreground'>
                        {statusQ.isLoading ? t('common.loading') : t('common.empty')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    (status?.todayUsage ?? []).map((u) => (
                      <TableRow key={`${u.accountId}-${u.day}`}>
                        <TableCell className='font-mono text-xs'>{u.accountId}</TableCell>
                        <TableCell className='font-mono text-xs tabular-nums'>{u.day}</TableCell>
                        <TableCell className='font-mono text-xs tabular-nums'>{u.requests}</TableCell>
                        <TableCell className='font-mono text-xs tabular-nums'>{u.promptTokens}</TableCell>
                        <TableCell className='font-mono text-xs tabular-nums'>{u.completionTokens}</TableCell>
                        <TableCell className='font-mono text-xs font-semibold tabular-nums'>
                          {u.totalTokens}
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      </Main>

      <ConfirmDialog
        open={reindexConfirmOpen}
        onOpenChange={setReindexConfirmOpen}
        title={t('ai.reindexConfirmTitle')}
        desc={t('ai.reindexConfirmDesc')}
        confirmText={t('ai.reindexBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={reindexMut.isPending}
        handleConfirm={() => reindexMut.mutate()}
      />
    </>
  )
}
