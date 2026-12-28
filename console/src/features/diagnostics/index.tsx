import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import copy from 'copy-to-clipboard'
import {
  Activity,
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  ScrollText,
  Send,
  ShieldAlert,
  SlidersHorizontal,
  Terminal,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner } from '@/components/query-error-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

export type DiagnosticsTab = 'logs' | 'console' | 'bundle'

interface DiagnosticsPageProps {
  initialTab?: DiagnosticsTab
  onTabChange?: (tab: DiagnosticsTab) => void
}

interface ConsoleEntry {
  id: string
  command: string
  ok: boolean
  output: string
  durationMs: number
  executedAt: string
}

const MAX_RENDERED_LOGS = 800

function levelBadgeClass(level: string): string {
  switch (level.toUpperCase()) {
    case 'ERROR':
      return 'bg-red-500/15 text-red-400 border-red-500/30'
    case 'WARN':
      return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
    case 'DEBUG':
      return 'bg-sky-500/15 text-sky-400 border-sky-500/30'
    default:
      return 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30'
  }
}

export function DiagnosticsPage({
  initialTab = 'logs',
  onTabChange,
}: DiagnosticsPageProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const hasPermission = useAuthStore((s) => s.hasPermission)
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const canRead = hasPermission('admin.diagnostics.read')
  const canChangeLevel = hasPermission('admin.diagnostics.logs.level')
  const canExec = hasPermission('admin.diagnostics.exec')

  const [localTab, setLocalTab] = useState<DiagnosticsTab>(initialTab)
  const tab = onTabChange ? initialTab : localTab

  const handleTabChange = (next: string) => {
    const resolved: DiagnosticsTab =
      next === 'console' || next === 'bundle' ? next : 'logs'
    setLocalTab(resolved)
    onTabChange?.(resolved)
  }

  // --- Tab 1: Live Runtime Logs ---
  const [minLevel, setMinLevel] = useState<string>('INFO')
  const [searchQuery, setSearchQuery] = useState<string>('')
  const [categoryFilter, setCategoryFilter] = useState<string>('')
  const [correlationFilter, setCorrelationFilter] = useState<string>('')
  const [streaming, setStreaming] = useState<boolean>(false)
  const [streamConnected, setStreamConnected] = useState<boolean>(false)
  const [autoScroll, setAutoScroll] = useState<boolean>(true)
  const [streamedEntries, setStreamedEntries] = useState<adminAPI.DiagnosticLogEntry[]>([])
  const [clearedSnapshot, setClearedSnapshot] = useState<boolean>(false)
  const [expandedSeqs, setExpandedSeqs] = useState<Record<number, boolean>>({})
  const [targetLevel, setTargetLevel] = useState<string>('DEBUG')
  const [levelTtlMinutes, setLevelTtlMinutes] = useState<string>('15')
  const [updatingLevel, setUpdatingLevel] = useState<boolean>(false)
  const logViewportRef = useRef<HTMLDivElement | null>(null)

  const logsQuery = useQuery({
    queryKey: [
      'admin-diagnostics-logs',
      minLevel,
      searchQuery,
      categoryFilter,
      correlationFilter,
    ],
    queryFn: () =>
      adminAPI.listAdminDiagnosticLogs({
        level: minLevel === 'ALL' ? undefined : minLevel,
        q: searchQuery.trim() || undefined,
        category: categoryFilter.trim() || undefined,
        correlationId: correlationFilter.trim() || undefined,
        limit: 300,
      }),
    enabled: canRead,
    refetchOnWindowFocus: false,
  })

  const liveEntries = useMemo(
    () =>
      streaming
        ? streamedEntries
        : clearedSnapshot
          ? []
          : (logsQuery.data?.items ?? []),
    [streaming, streamedEntries, clearedSnapshot, logsQuery.data?.items],
  )
  const isLiveConnected = streaming && streamConnected

  useEffect(() => {
    if (!streaming || !canRead) {
      return
    }
    const close = adminAPI.openAdminDiagnosticLogStream(
      {
        level: minLevel === 'ALL' ? undefined : minLevel,
        q: searchQuery.trim() || undefined,
        category: categoryFilter.trim() || undefined,
        correlationId: correlationFilter.trim() || undefined,
        limit: 200,
      },
      {
        onOpen: () => setStreamConnected(true),
        onEntry: (entry) => {
          setStreamedEntries((prev) => {
            if (prev.length > 0 && prev[prev.length - 1]?.seq === entry.seq) {
              return prev
            }
            const next = [...prev, entry]
            return next.length > MAX_RENDERED_LOGS
              ? next.slice(next.length - MAX_RENDERED_LOGS)
              : next
          })
        },
        onError: (err) => {
          setStreamConnected(false)
          setStreaming(false)
          toast.error(`${t('diagnostics.logs.streamError')}: ${err.message}`)
        },
      },
    )
    return () => {
      close()
      setStreamConnected(false)
    }
  }, [streaming, canRead, minLevel, searchQuery, categoryFilter, correlationFilter, t])

  useEffect(() => {
    if (!autoScroll || !logViewportRef.current) return
    logViewportRef.current.scrollTop = logViewportRef.current.scrollHeight
  }, [liveEntries, autoScroll])

  const stats = logsQuery.data?.stats

  const handleApplyLevel = async (resetToBase = false) => {
    if (!canChangeLevel) return
    setUpdatingLevel(true)
    try {
      const ttlSeconds = resetToBase ? 0 : Math.max(60, Number(levelTtlMinutes) * 60)
      const level = resetToBase ? (stats?.baseLevel || 'INFO') : targetLevel
      await adminAPI.setAdminDiagnosticLogLevel({ level, ttlSeconds })
      toast.success(
        resetToBase
          ? t('diagnostics.logs.levelResetSuccess')
          : t('diagnostics.logs.levelUpdatedSuccess', {
              level,
              minutes: levelTtlMinutes,
            }),
      )
      await qc.invalidateQueries({ queryKey: ['admin-diagnostics-logs'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setUpdatingLevel(false)
    }
  }

  const handleCopyFilteredLogs = () => {
    const text = liveEntries
      .map((entry) => {
        const attrs =
          entry.attrs && Object.keys(entry.attrs).length > 0
            ? ` ${JSON.stringify(entry.attrs)}`
            : ''
        const corr = entry.correlationId ? ` [req:${entry.correlationId}]` : ''
        return `${entry.time} [${entry.level}]${corr} ${entry.message}${attrs}`
      })
      .join('\n')
    copy(text)
    toast.success(t('diagnostics.logs.copiedCount', { count: liveEntries.length }))
  }

  // --- Tab 2: Diagnostic Console ---
  const [commandInput, setCommandInput] = useState<string>('')
  const [commandHistory, setCommandHistory] = useState<string[]>([])
  const [historyCursor, setHistoryCursor] = useState<number>(-1)
  const [consoleOutput, setConsoleOutput] = useState<ConsoleEntry[]>([])
  const [runningCommand, setRunningCommand] = useState<boolean>(false)
  const consoleEndRef = useRef<HTMLDivElement | null>(null)

  const commandsQuery = useQuery({
    queryKey: ['admin-diagnostics-commands'],
    queryFn: () => adminAPI.listAdminDiagnosticCommands(),
    enabled: canRead || canExec,
    refetchOnWindowFocus: false,
  })

  const availableCommands = useMemo(
    () => commandsQuery.data?.commands ?? [],
    [commandsQuery.data],
  )

  const runCommand = useCallback(
    async (rawCmd: string) => {
      const cmd = rawCmd.trim()
      if (!cmd || !canExec) return
      setRunningCommand(true)
      setCommandHistory((prev) =>
        prev[0] === cmd ? prev : [cmd, ...prev.slice(0, 49)],
      )
      setHistoryCursor(-1)
      try {
        const res = await adminAPI.execAdminDiagnosticCommand(
          cmd,
          bearerToken || undefined,
        )
        setConsoleOutput((prev) => [
          ...prev,
          {
            id: `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
            command: res.command,
            ok: res.ok,
            output: res.output,
            durationMs: res.durationMs,
            executedAt: res.executedAt,
          },
        ])
        setCommandInput('')
      } catch (err) {
        const parsed = parseAdminError(err)
        setConsoleOutput((prev) => [
          ...prev,
          {
            id: `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
            command: cmd,
            ok: false,
            output: `[${parsed.code}] ${parsed.message}`,
            durationMs: 0,
            executedAt: new Date().toISOString(),
          },
        ])
      } finally {
        setRunningCommand(false)
        setTimeout(() => consoleEndRef.current?.scrollIntoView({ behavior: 'smooth' }), 30)
      }
    },
    [bearerToken, canExec],
  )

  const handleConsoleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      void runCommand(commandInput)
      return
    }
    if (e.key === 'ArrowUp' && commandHistory.length > 0) {
      e.preventDefault()
      const nextIdx = Math.min(historyCursor + 1, commandHistory.length - 1)
      setHistoryCursor(nextIdx)
      setCommandInput(commandHistory[nextIdx] ?? '')
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (historyCursor <= 0) {
        setHistoryCursor(-1)
        setCommandInput('')
      } else {
        const nextIdx = historyCursor - 1
        setHistoryCursor(nextIdx)
        setCommandInput(commandHistory[nextIdx] ?? '')
      }
      return
    }
    if (e.key === 'Tab') {
      e.preventDefault()
      const prefix = commandInput.trim().toLowerCase()
      if (!prefix) return
      const match = availableCommands.find((c) =>
        c.name.toLowerCase().startsWith(prefix),
      )
      if (match) setCommandInput(match.name)
      return
    }
    if (e.ctrlKey && e.key.toLowerCase() === 'l') {
      e.preventDefault()
      setConsoleOutput([])
    }
  }

  // --- Tab 3: AI Diagnostic Bundle ---
  const [bundleIncludeLogs, setBundleIncludeLogs] = useState<boolean>(true)
  const [bundleIncludeProbes, setBundleIncludeProbes] = useState<boolean>(true)
  const [bundleIncludeRuntime, setBundleIncludeRuntime] = useState<boolean>(true)
  const [bundleMinLevel, setBundleMinLevel] = useState<string>('WARN')
  const [bundleData, setBundleData] = useState<adminAPI.DiagnosticBundleResponse | null>(null)
  const [generatingBundle, setGeneratingBundle] = useState<boolean>(false)
  const [copiedBundle, setCopiedBundle] = useState<boolean>(false)

  const handleGenerateBundle = async () => {
    if (!canRead) return
    setGeneratingBundle(true)
    try {
      const res = await adminAPI.generateAdminDiagnosticBundle({
        includeLogs: bundleIncludeLogs,
        includeProbes: bundleIncludeProbes,
        includeRuntime: bundleIncludeRuntime,
        minLevel: bundleMinLevel,
        format: 'markdown',
      })
      setBundleData(res)
      toast.success(t('diagnostics.bundle.generatedToast'))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setGeneratingBundle(false)
    }
  }

  const handleCopyBundleMarkdown = () => {
    if (!bundleData) return
    copy(bundleData.markdown)
    setCopiedBundle(true)
    toast.success(t('diagnostics.bundle.copiedMarkdownToast'))
    setTimeout(() => setCopiedBundle(false), 1800)
  }

  const handleDownloadBundle = (kind: 'markdown' | 'json') => {
    if (!bundleData) return
    const content =
      kind === 'markdown'
        ? bundleData.markdown
        : JSON.stringify(bundleData.snapshot, null, 2)
    const mime =
      kind === 'markdown' ? 'text/markdown;charset=utf-8' : 'application/json;charset=utf-8'
    const ext = kind === 'markdown' ? 'md' : 'json'
    const blob = new Blob([content], { type: mime })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `kanri-diagnostic-bundle-${new Date().toISOString().replace(/[:.]/g, '-')}.${ext}`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <>
      <ConsoleHeader />

      <Main className='space-y-4'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>
              {t('diagnostics.title')}
            </h1>
            <p className='text-sm text-muted-foreground'>
              {t('diagnostics.subtitle')}
            </p>
          </div>
          {stats && (
            <div className='flex flex-wrap items-center gap-2 text-xs tabular-nums'>
              <Badge variant='outline' className='gap-1 font-mono'>
                <Activity className='h-3 w-3' />
                {t('diagnostics.stats.level')}: {stats.currentLevel}
              </Badge>
              <Badge variant='outline' className='font-mono'>
                {t('diagnostics.stats.buffered')}: {stats.buffered}/{stats.capacity}
              </Badge>
              {stats.dropped > 0 && (
                <Badge variant='secondary' className='font-mono'>
                  {t('diagnostics.stats.dropped')}: {stats.dropped}
                </Badge>
              )}
              {stats.levelExpiresAt && (
                <Badge variant='destructive' className='font-mono'>
                  {t('diagnostics.stats.overrideUntil', {
                    time: new Date(stats.levelExpiresAt).toLocaleTimeString(),
                  })}
                </Badge>
              )}
            </div>
          )}
        </div>
        <Tabs value={tab} onValueChange={handleTabChange}>
          <TabsList>
            <TabsTrigger value='logs' className='gap-1.5'>
              <ScrollText className='h-4 w-4' />
              {t('diagnostics.tabs.logs')}
            </TabsTrigger>
            <TabsTrigger value='console' className='gap-1.5'>
              <Terminal className='h-4 w-4' />
              {t('diagnostics.tabs.console')}
            </TabsTrigger>
            <TabsTrigger value='bundle' className='gap-1.5'>
              <Bot className='h-4 w-4' />
              {t('diagnostics.tabs.bundle')}
            </TabsTrigger>
          </TabsList>

          {/* TAB 1: LIVE LOGS */}
          <TabsContent value='logs' className='space-y-4'>
            <Card>
              <CardHeader className='pb-3'>
                <div className='flex flex-wrap items-center justify-between gap-3'>
                  <div>
                    <CardTitle className='text-base'>
                      {t('diagnostics.logs.title')}
                    </CardTitle>
                    <CardDescription>
                      {t('diagnostics.logs.description')}
                    </CardDescription>
                  </div>
                  <div className='flex flex-wrap items-center gap-2'>
                    <Button
                      size='sm'
                      variant={streaming ? 'destructive' : 'default'}
                      onClick={() => {
                        setClearedSnapshot(false)
                        if (!streaming) {
                          setStreamedEntries([])
                        }
                        setStreaming((prev) => !prev)
                      }}
                      disabled={!canRead}
                    >
                      {streaming ? (
                        <>
                          <Pause className='mr-1.5 h-3.5 w-3.5' />
                          {t('diagnostics.logs.pauseStream')}
                        </>
                      ) : (
                        <>
                          <Play className='mr-1.5 h-3.5 w-3.5' />
                          {t('diagnostics.logs.startStream')}
                        </>
                      )}
                    </Button>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => {
                        setClearedSnapshot(false)
                        void logsQuery.refetch()
                      }}
                      disabled={logsQuery.isFetching || streaming}
                    >
                      <RefreshCw className='mr-1.5 h-3.5 w-3.5' />
                      {t('common.refresh')}
                    </Button>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={handleCopyFilteredLogs}
                      disabled={liveEntries.length === 0}
                    >
                      <Copy className='mr-1.5 h-3.5 w-3.5' />
                      {t('diagnostics.logs.copyAll')}
                    </Button>
                    <Button
                      size='sm'
                      variant='ghost'
                      onClick={() => {
                        if (streaming) {
                          setStreamedEntries([])
                        } else {
                          setClearedSnapshot(true)
                        }
                      }}
                    >
                      <Trash2 className='mr-1.5 h-3.5 w-3.5' />
                      {t('common.clear')}
                    </Button>
                  </div>
                </div>
              </CardHeader>

              <CardContent className='space-y-3'>
                <div className='grid gap-2 md:grid-cols-5'>
                  <Select value={minLevel} onValueChange={setMinLevel}>
                    <SelectTrigger aria-label={t('diagnostics.logs.minLevel')}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value='DEBUG'>DEBUG+</SelectItem>
                      <SelectItem value='INFO'>INFO+</SelectItem>
                      <SelectItem value='WARN'>WARN+</SelectItem>
                      <SelectItem value='ERROR'>ERROR</SelectItem>
                    </SelectContent>
                  </Select>
                  <Input
                    placeholder={t('diagnostics.logs.searchPlaceholder')}
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    className='md:col-span-2'
                  />
                  <Input
                    placeholder={t('diagnostics.logs.categoryPlaceholder')}
                    value={categoryFilter}
                    onChange={(e) => setCategoryFilter(e.target.value)}
                  />
                  <Input
                    placeholder={t('diagnostics.logs.correlationPlaceholder')}
                    value={correlationFilter}
                    onChange={(e) => setCorrelationFilter(e.target.value)}
                  />
                </div>

                {canChangeLevel && (
                  <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-2 text-xs'>
                    <div className='flex items-center gap-2 font-medium'>
                      <SlidersHorizontal className='h-3.5 w-3.5 text-muted-foreground' />
                      {t('diagnostics.logs.levelControlTitle')}
                    </div>
                    <div className='flex flex-wrap items-center gap-2'>
                      <Select value={targetLevel} onValueChange={setTargetLevel}>
                        <SelectTrigger className='h-8 w-28 text-xs'>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value='DEBUG'>DEBUG</SelectItem>
                          <SelectItem value='INFO'>INFO</SelectItem>
                          <SelectItem value='WARN'>WARN</SelectItem>
                          <SelectItem value='ERROR'>ERROR</SelectItem>
                        </SelectContent>
                      </Select>
                      <Select
                        value={levelTtlMinutes}
                        onValueChange={setLevelTtlMinutes}
                      >
                        <SelectTrigger className='h-8 w-28 text-xs'>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value='5'>5 min</SelectItem>
                          <SelectItem value='15'>15 min</SelectItem>
                          <SelectItem value='30'>30 min</SelectItem>
                          <SelectItem value='60'>60 min</SelectItem>
                        </SelectContent>
                      </Select>
                      <Button
                        size='sm'
                        variant='secondary'
                        className='h-8 text-xs'
                        disabled={updatingLevel}
                        onClick={() => void handleApplyLevel(false)}
                      >
                        {t('diagnostics.logs.applyLevel')}
                      </Button>
                      <Button
                        size='sm'
                        variant='ghost'
                        className='h-8 text-xs'
                        disabled={updatingLevel}
                        onClick={() => void handleApplyLevel(true)}
                      >
                        <RotateCcw className='mr-1 h-3 w-3' />
                        {t('diagnostics.logs.resetLevel')}
                      </Button>
                    </div>
                  </div>
                )}

                <div className='flex items-center justify-between text-xs text-muted-foreground'>
                  <div className='flex items-center gap-2'>
                    <span
                      className={`inline-block h-2 w-2 rounded-full ${
                        isLiveConnected
                          ? 'bg-emerald-500'
                          : streaming
                            ? 'bg-amber-500'
                            : 'bg-muted-foreground/40'
                      }`}
                    />
                    <span>
                      {isLiveConnected
                        ? t('diagnostics.logs.streamLive')
                        : t('diagnostics.logs.snapshotMode', {
                            count: liveEntries.length,
                          })}
                    </span>
                  </div>
                  <label className='flex cursor-pointer items-center gap-1.5'>
                    <Checkbox
                      checked={autoScroll}
                      onCheckedChange={(v) => setAutoScroll(Boolean(v))}
                    />
                    <span>{t('diagnostics.logs.autoScroll')}</span>
                  </label>
                </div>

                {logsQuery.isError && !streaming && (
                  <QueryErrorBanner
                    error={logsQuery.error}
                    onRetry={() => void logsQuery.refetch()}
                    isRetrying={logsQuery.isFetching}
                    testId='diagnostics-logs-error'
                  />
                )}

                <div
                  ref={logViewportRef}
                  data-testid='diagnostics-log-viewport'
                  className='h-[480px] overflow-auto rounded-lg border bg-zinc-950 p-3 font-mono text-xs text-zinc-100'
                >
                  {liveEntries.length === 0 ? (
                    <div className='flex h-full items-center justify-center text-zinc-400'>
                      {logsQuery.isLoading
                        ? t('common.loading')
                        : t('diagnostics.logs.empty')}
                    </div>
                  ) : (
                    <div className='space-y-1'>
                      {liveEntries.map((entry) => {
                        const hasAttrs =
                          entry.attrs && Object.keys(entry.attrs).length > 0
                        const expanded = Boolean(expandedSeqs[entry.seq])
                        return (
                          <div
                            key={entry.seq}
                            className='rounded px-1.5 py-1 hover:bg-zinc-900/90'
                          >
                            <div className='flex items-start gap-2'>
                              <button
                                type='button'
                                className='mt-0.5 text-zinc-500 hover:text-zinc-200'
                                disabled={!hasAttrs}
                                onClick={() =>
                                  setExpandedSeqs((prev) => ({
                                    ...prev,
                                    [entry.seq]: !prev[entry.seq],
                                  }))
                                }
                                aria-label={t('diagnostics.logs.toggleAttrs')}
                              >
                                {hasAttrs ? (
                                  expanded ? (
                                    <ChevronDown className='h-3.5 w-3.5' />
                                  ) : (
                                    <ChevronRight className='h-3.5 w-3.5' />
                                  )
                                ) : (
                                  <span className='inline-block w-3.5' />
                                )}
                              </button>
                              <span className='shrink-0 text-zinc-500 tabular-nums'>
                                {new Date(entry.time).toLocaleTimeString()}
                              </span>
                              <span
                                className={`shrink-0 rounded border px-1.5 py-0 text-[10px] font-semibold ${levelBadgeClass(entry.level)}`}
                              >
                                {entry.level}
                              </span>
                              {entry.category && (
                                <span className='shrink-0 text-zinc-400'>
                                  [{entry.category}]
                                </span>
                              )}
                              {entry.correlationId && (
                                <button
                                  type='button'
                                  className='shrink-0 text-sky-400 underline-offset-2 hover:underline'
                                  onClick={() =>
                                    setCorrelationFilter(entry.correlationId ?? '')
                                  }
                                >
                                  {entry.correlationId.slice(0, 12)}
                                </button>
                              )}
                              <span className='min-w-0 flex-1 break-all text-zinc-100'>
                                {entry.message}
                              </span>
                            </div>
                            {hasAttrs && expanded && (
                              <pre className='mt-1 ml-6 overflow-x-auto rounded bg-zinc-900 p-2 text-[11px] text-zinc-300'>
                                {JSON.stringify(entry.attrs, null, 2)}
                              </pre>
                            )}
                          </div>
                        )
                      })}
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* TAB 2: DIAGNOSTIC COMMAND CONSOLE */}
          <TabsContent value='console' className='space-y-4'>
            {commandsQuery.data?.allowMutatingCommands && (
              <ElevatedBearerBar
                description={t('diagnostics.console.sudoDescription')}
              />
            )}
            <Card>
              <CardHeader className='pb-3'>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <div>
                    <CardTitle className='text-base'>
                      {t('diagnostics.console.title')}
                    </CardTitle>
                    <CardDescription>
                      {t('diagnostics.console.description')}
                    </CardDescription>
                  </div>
                  <Badge variant='outline' className='gap-1 text-xs'>
                    <ShieldAlert className='h-3.5 w-3.5' />
                    {t('diagnostics.console.allowlistBadge')}
                  </Badge>
                </div>
              </CardHeader>
              <CardContent className='space-y-3'>
                {commandsQuery.isError && (
                  <QueryErrorBanner
                    error={commandsQuery.error}
                    onRetry={() => void commandsQuery.refetch()}
                    isRetrying={commandsQuery.isFetching}
                    testId='diagnostics-commands-error'
                  />
                )}
                <div className='flex flex-wrap gap-1.5'>
                  {availableCommands.map((cmd) => (
                    <Button
                      key={cmd.name}
                      type='button'
                      size='sm'
                      variant='outline'
                      className='h-7 font-mono text-xs'
                      disabled={!canExec || runningCommand}
                      title={cmd.description}
                      onClick={() => {
                        if (cmd.mutating) {
                          setCommandInput(cmd.usage)
                        } else {
                          void runCommand(cmd.name)
                        }
                      }}
                    >
                      {cmd.name}
                      {cmd.mutating && (
                        <span className='ml-1 rounded bg-amber-500/20 px-1 text-[10px] text-amber-600 dark:text-amber-300'>
                          sudo
                        </span>
                      )}
                    </Button>
                  ))}
                </div>

                <div
                  data-testid='diagnostics-console-output'
                  className='h-[400px] overflow-auto rounded-lg border bg-zinc-950 p-3 font-mono text-xs text-zinc-100'
                >
                  {consoleOutput.length === 0 ? (
                    <div className='text-zinc-400'>
                      {t('diagnostics.console.welcome')}
                    </div>
                  ) : (
                    <div className='space-y-3'>
                      {consoleOutput.map((item) => (
                        <div
                          key={item.id}
                          className='border-b border-zinc-800/80 pb-2 last:border-b-0'
                        >
                          <div className='flex items-center justify-between gap-2'>
                            <div className='flex items-center gap-2'>
                              <span className='text-emerald-400'>kanri-diag&gt;</span>
                              <span className='font-semibold text-zinc-100'>
                                {item.command}
                              </span>
                              <span
                                className={
                                  item.ok ? 'text-emerald-400' : 'text-red-400'
                                }
                              >
                                [{item.ok ? 'OK' : 'ERR'} · {item.durationMs}ms]
                              </span>
                            </div>
                            <Button
                              type='button'
                              size='sm'
                              variant='ghost'
                              className='h-6 px-2 text-zinc-400 hover:text-zinc-100'
                              onClick={() => {
                                copy(item.output)
                                toast.success(t('common.copied'))
                              }}
                            >
                              <Copy className='h-3 w-3' />
                            </Button>
                          </div>
                          <pre className='mt-1.5 whitespace-pre-wrap break-words text-zinc-200'>
                            {item.output}
                          </pre>
                        </div>
                      ))}
                      <div ref={consoleEndRef} />
                    </div>
                  )}
                </div>

                <div className='flex items-center gap-2'>
                  <div className='relative flex-1'>
                    <span className='pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 font-mono text-xs text-emerald-500'>
                      kanri-diag&gt;
                    </span>
                    <Input
                      data-testid='diagnostics-console-input'
                      className='pl-28 font-mono text-xs'
                      placeholder={t('diagnostics.console.inputPlaceholder')}
                      value={commandInput}
                      disabled={!canExec || runningCommand}
                      onChange={(e) => setCommandInput(e.target.value)}
                      onKeyDown={handleConsoleKeyDown}
                    />
                  </div>
                  <Button
                    type='button'
                    disabled={!canExec || runningCommand || !commandInput.trim()}
                    onClick={() => void runCommand(commandInput)}
                  >
                    <Send className='mr-1.5 h-3.5 w-3.5' />
                    {t('diagnostics.console.run')}
                  </Button>
                  <Button
                    type='button'
                    variant='ghost'
                    onClick={() => setConsoleOutput([])}
                  >
                    {t('common.clear')}
                  </Button>
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* TAB 3: AI DIAGNOSTIC BUNDLE */}
          <TabsContent value='bundle' className='space-y-4'>
            <Card>
              <CardHeader>
                <CardTitle className='text-base'>
                  {t('diagnostics.bundle.title')}
                </CardTitle>
                <CardDescription>
                  {t('diagnostics.bundle.description')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='flex flex-wrap items-center gap-4 rounded-lg border bg-muted/20 p-3 text-sm'>
                  <label className='flex cursor-pointer items-center gap-2'>
                    <Checkbox
                      checked={bundleIncludeRuntime}
                      onCheckedChange={(v) => setBundleIncludeRuntime(Boolean(v))}
                    />
                    <span>{t('diagnostics.bundle.includeRuntime')}</span>
                  </label>
                  <label className='flex cursor-pointer items-center gap-2'>
                    <Checkbox
                      checked={bundleIncludeProbes}
                      onCheckedChange={(v) => setBundleIncludeProbes(Boolean(v))}
                    />
                    <span>{t('diagnostics.bundle.includeProbes')}</span>
                  </label>
                  <label className='flex cursor-pointer items-center gap-2'>
                    <Checkbox
                      checked={bundleIncludeLogs}
                      onCheckedChange={(v) => setBundleIncludeLogs(Boolean(v))}
                    />
                    <span>{t('diagnostics.bundle.includeLogs')}</span>
                  </label>
                  <div className='flex items-center gap-2'>
                    <Label className='text-xs text-muted-foreground'>
                      {t('diagnostics.logs.minLevel')}
                    </Label>
                    <Select
                      value={bundleMinLevel}
                      onValueChange={setBundleMinLevel}
                    >
                      <SelectTrigger className='h-8 w-28 text-xs'>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value='INFO'>INFO+</SelectItem>
                        <SelectItem value='WARN'>WARN+</SelectItem>
                        <SelectItem value='ERROR'>ERROR</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <Button
                    type='button'
                    className='ml-auto'
                    disabled={!canRead || generatingBundle}
                    onClick={() => void handleGenerateBundle()}
                  >
                    <Bot className='mr-1.5 h-4 w-4' />
                    {generatingBundle
                      ? t('common.loading')
                      : t('diagnostics.bundle.generate')}
                  </Button>
                </div>

                {bundleData && (
                  <div className='space-y-2'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <span className='text-xs text-muted-foreground'>
                        {t('diagnostics.bundle.generatedAt', {
                          time: new Date(bundleData.generatedAt).toLocaleString(),
                        })}
                      </span>
                      <div className='flex items-center gap-2'>
                        <Button
                          type='button'
                          size='sm'
                          onClick={handleCopyBundleMarkdown}
                        >
                          {copiedBundle ? (
                            <Check className='mr-1.5 h-3.5 w-3.5' />
                          ) : (
                            <Copy className='mr-1.5 h-3.5 w-3.5' />
                          )}
                          {t('diagnostics.bundle.copyForAgent')}
                        </Button>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => handleDownloadBundle('markdown')}
                        >
                          <Download className='mr-1.5 h-3.5 w-3.5' />
                          .md
                        </Button>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => handleDownloadBundle('json')}
                        >
                          <Download className='mr-1.5 h-3.5 w-3.5' />
                          .json
                        </Button>
                      </div>
                    </div>
                    <pre
                      data-testid='diagnostics-bundle-preview'
                      className='max-h-[460px] overflow-auto rounded-lg border bg-zinc-950 p-4 font-mono text-xs text-zinc-100 whitespace-pre-wrap'
                    >
                      {bundleData.markdown}
                    </pre>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>
      </Main>
    </>
  )
}
