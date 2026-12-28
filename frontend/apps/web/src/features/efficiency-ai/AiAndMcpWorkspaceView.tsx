'use client'

import { useMemo, useState, type FormEvent } from 'react'
import { Link } from '@/lib/navigation'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import copy from 'copy-to-clipboard'
import {
  Bot,
  Check,
  Copy,
  ExternalLink,
  FileText,
  Gauge,
  KeyRound,
  Loader2,
  Plug,
  RefreshCw,
  Search,
  Send,
  Settings,
  ShieldCheck,
  Sparkles,
  Terminal,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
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
import { Textarea } from '@/components/ui/textarea'
import './i18n'
import {
  askAiRag,
  fetchEnrichedSpaces,
  fetchMcpLogs,
  fetchMyAiUsage,
  mintMcpToken,
  resolveMcpEndpointUrl,
  searchAiSemantic,
  type AiCitation,
  type AiSearchHit,
} from './api'

interface ChatMessage {
  id: string
  role: 'user' | 'assistant'
  content: string
  citations?: AiCitation[]
  model?: string
  tokens?: number
}

type McpClientKind = 'claude' | 'cursor' | 'antigravity' | 'generic'

const MCP_SCOPE_OPTIONS: Array<{
  scope: string
  labelKey: string
  required?: boolean
  defaultOn?: boolean
}> = [
  { scope: 'mcp:tools', labelKey: 'effAi.ai.mcp.scopeMcpTools', required: true, defaultOn: true },
  { scope: 'spaces:read', labelKey: 'effAi.ai.mcp.scopeSpacesRead', defaultOn: true },
  { scope: 'files:preview', labelKey: 'effAi.ai.mcp.scopeFilesPreview', defaultOn: true },
  { scope: 'ai:query', labelKey: 'effAi.ai.mcp.scopeAiQuery', defaultOn: true },
  { scope: 'files:write', labelKey: 'effAi.ai.mcp.scopeFilesWrite', defaultOn: false },
  { scope: 'tasks:write', labelKey: 'effAi.ai.mcp.scopeTasksWrite', defaultOn: false },
  { scope: 'comments:write', labelKey: 'effAi.ai.mcp.scopeCommentsWrite', defaultOn: false },
]

function buildClientConfig(
  client: McpClientKind,
  endpointUrl: string,
  token: string,
): string {
  const bearer = token.trim() || '<YOUR_KANRI_MCP_PAT>'
  switch (client) {
    case 'claude':
      return JSON.stringify(
        {
          mcpServers: {
            kanri: {
              command: 'npx',
              args: [
                '-y',
                'mcp-remote',
                endpointUrl,
                '--header',
                `Authorization: Bearer ${bearer}`,
              ],
            },
          },
        },
        null,
        2,
      )
    case 'cursor':
      return JSON.stringify(
        {
          mcpServers: {
            kanri: {
              url: endpointUrl,
              headers: {
                Authorization: `Bearer ${bearer}`,
              },
            },
          },
        },
        null,
        2,
      )
    case 'antigravity':
      return JSON.stringify(
        {
          mcpServers: {
            kanri: {
              serverUrl: endpointUrl,
              headers: {
                Authorization: `Bearer ${bearer}`,
              },
            },
          },
        },
        null,
        2,
      )
    case 'generic':
      return JSON.stringify(
        {
          transport: 'streamable-http',
          endpoint: endpointUrl,
          headers: {
            Authorization: `Bearer ${bearer}`,
            'Content-Type': 'application/json',
          },
        },
        null,
        2,
      )
  }
}

export function AiAndMcpWorkspaceView() {
  const { t, i18n } = useTranslation('kanri')
  const { siteConfig, isAdmin, consoleUrl, publicUrl } = useBootstrap()
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)

  const aiEnabled = Boolean(siteConfig.ai?.enabled)
  const adminAiUrl = `${consoleUrl.replace(/\/+$/, '')}/ai`

  const [mainTab, setMainTab] = useState<'knowledge' | 'mcp'>('knowledge')
  const [knowledgeMode, setKnowledgeMode] = useState<'ask' | 'search'>('ask')
  const [spaceScope, setSpaceScope] = useState<string>(activeSpaceId || 'all')

  // Knowledge Q&A state
  const [question, setQuestion] = useState('')
  const [messages, setMessages] = useState<ChatMessage[]>([])

  // Hybrid Semantic Search state
  const [searchQuery, setSearchQuery] = useState('')
  const [searchHits, setSearchHits] = useState<AiSearchHit[] | null>(null)

  // MCP Hub state
  const [tokenMode, setTokenMode] = useState<'mint' | 'existing'>('mint')
  const [tokenName, setTokenName] = useState('')
  const [expiryDays, setExpiryDays] = useState('90')
  const [selectedScopes, setSelectedScopes] = useState<string[]>(
    MCP_SCOPE_OPTIONS.filter((s) => s.defaultOn).map((s) => s.scope),
  )
  const [allowedSpaceIds, setAllowedSpaceIds] = useState<string[]>([])
  const [mintedToken, setMintedToken] = useState('')
  const [existingToken, setExistingToken] = useState('')
  const [mcpClientTab, setMcpClientTab] = useState<McpClientKind>('claude')
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const spacesQ = useQuery({
    queryKey: ['spaces', 'enriched'],
    queryFn: ({ signal }) => fetchEnrichedSpaces(signal),
    staleTime: 60_000,
  })
  const spaces = spacesQ.data ?? []
  const spaceNameMap = useMemo(() => {
    const m = new Map<string, string>()
    for (const sp of spaces) m.set(sp.spaceId, sp.name)
    return m
  }, [spaces])

  const usageQ = useQuery({
    queryKey: ['ai', 'usage', 'me'],
    queryFn: ({ signal }) => fetchMyAiUsage(signal),
    enabled: aiEnabled && mainTab === 'knowledge',
    retry: false,
  })

  const mcpLogsQ = useQuery({
    queryKey: ['mcp', 'logs'],
    queryFn: ({ signal }) => fetchMcpLogs(50, signal),
    enabled: mainTab === 'mcp',
    retry: false,
  })

  const askMut = useMutation({
    mutationFn: (q: string) =>
      askAiRag({
        question: q,
        spaceId: spaceScope !== 'all' ? spaceScope : undefined,
      }),
    onSuccess: (res) => {
      setMessages((prev) => [
        ...prev,
        {
          id: `a-${Date.now()}`,
          role: 'assistant',
          content: res.answer || '',
          citations: res.citations ?? [],
          model: res.model,
          tokens: (res.promptTokens || 0) + (res.completionTokens || 0),
        },
      ])
      void usageQ.refetch()
    },
    onError: (err) => {
      const msg = mapApiError(err).message
      toast.error(msg)
      setMessages((prev) => [
        ...prev,
        { id: `e-${Date.now()}`, role: 'assistant', content: msg },
      ])
    },
  })

  const searchMut = useMutation({
    mutationFn: (q: string) =>
      searchAiSemantic({
        query: q,
        spaceId: spaceScope !== 'all' ? spaceScope : undefined,
        limit: 20,
      }),
    onSuccess: (hits) => {
      setSearchHits(hits)
      void usageQ.refetch()
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const mintMut = useMutation({
    mutationFn: () =>
      mintMcpToken({
        name: tokenName.trim() || t('effAi.ai.mcp.tokenNameDefault'),
        scopes: Array.from(new Set(['mcp:tools', ...selectedScopes])),
        allowedSpaceIds,
        expiresInDays: Number(expiryDays) || 90,
      }),
    onSuccess: (res) => {
      if (res.token) {
        setMintedToken(res.token)
        toast.success(t('effAi.ai.mcp.mintSuccessToast'))
      }
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const handleAskSubmit = (e: FormEvent, overrideQuestion?: string) => {
    e.preventDefault()
    const clean = (overrideQuestion ?? question).trim()
    if (!clean || askMut.isPending) return
    setMessages((prev) => [...prev, { id: `u-${Date.now()}`, role: 'user', content: clean }])
    if (!overrideQuestion) setQuestion('')
    askMut.mutate(clean)
  }

  const handleSearchSubmit = (e: FormEvent) => {
    e.preventDefault()
    const clean = searchQuery.trim()
    if (!clean || searchMut.isPending) return
    searchMut.mutate(clean)
  }

  const handleCopy = async (text: string, id: string, successToastKey: string) => {
    try {
      let ok = await Promise.resolve(copy(text))
      if (!ok && typeof navigator !== 'undefined' && navigator.clipboard) {
        await navigator.clipboard.writeText(text)
        ok = true
      }
      if (ok) {
        setCopiedId(id)
        toast.success(t(successToastKey))
        setTimeout(() => {
          setCopiedId((curr) => (curr === id ? null : curr))
        }, 1800)
      } else {
        toast.error(t('effAi.common.copyFailed'))
      }
    } catch {
      toast.error(t('effAi.common.copyFailed'))
    }
  }

  const endpointUrl = useMemo(() => resolveMcpEndpointUrl(publicUrl), [publicUrl])
  const effectivePat = tokenMode === 'mint' ? mintedToken : existingToken
  const activeConfigSnippet = useMemo(
    () => buildClientConfig(mcpClientTab, endpointUrl, effectivePat),
    [mcpClientTab, endpointUrl, effectivePat],
  )

  const toggleScope = (scope: string, required?: boolean) => {
    if (required) return
    setSelectedScopes((prev) =>
      prev.includes(scope) ? prev.filter((s) => s !== scope) : [...prev, scope],
    )
  }

  const usage = usageQ.data
  const quotaPct =
    usage && usage.dailyQuota > 0
      ? Math.min(100, Math.round((usage.totalTokens / usage.dailyQuota) * 100))
      : 0

  return (
    <div
      className="mx-auto flex max-w-6xl flex-col gap-5 px-4 py-5 sm:px-6 lg:px-8"
      data-testid="ai-page"
    >
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex items-start gap-3">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/12 text-primary">
            <Sparkles className="size-5" />
          </span>
          <div>
            <h1 className="text-2xl font-semibold tracking-tight">{t('effAi.ai.title')}</h1>
            <p className="mt-0.5 text-sm text-muted-foreground">{t('effAi.ai.subtitle')}</p>
          </div>
        </div>

        <Tabs
          value={mainTab}
          onValueChange={(v) => setMainTab(v as 'knowledge' | 'mcp')}
        >
          <TabsList>
            <TabsTrigger value="knowledge" className="gap-1.5" data-testid="ai-tab-knowledge">
              <Bot className="size-3.5" />
              <span>{t('effAi.ai.tabKnowledge')}</span>
            </TabsTrigger>
            <TabsTrigger value="mcp" className="gap-1.5" data-testid="ai-tab-mcp">
              <Plug className="size-3.5" />
              <span>{t('effAi.ai.tabMcp')}</span>
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      {/* TAB 1: ACL-Aware Knowledge Q&A & Semantic Search */}
      {mainTab === 'knowledge' ? (
        !aiEnabled ? (
          <Card className="border-dashed" data-testid="ai-disabled-guide">
            <CardContent className="flex flex-col items-center justify-center gap-4 px-6 py-14 text-center">
              <span className="flex size-14 items-center justify-center rounded-2xl bg-primary/10 text-primary">
                <Sparkles className="size-7" />
              </span>
              <div className="max-w-lg space-y-1.5">
                <h2 className="text-lg font-semibold text-foreground">
                  {t('effAi.ai.disabledTitle')}
                </h2>
                <p className="text-sm leading-relaxed text-muted-foreground">
                  {isAdmin ? t('effAi.ai.disabledAdminDesc') : t('effAi.ai.disabledMemberDesc')}
                </p>
              </div>
              <div className="flex flex-wrap items-center justify-center gap-2.5">
                {isAdmin && (
                  <Button asChild data-testid="ai-configure-console-link">
                    <a href={adminAiUrl} target="_blank" rel="noopener noreferrer">
                      <Settings className="size-4" />
                      <span>{t('effAi.ai.configureInConsole')}</span>
                      <ExternalLink className="size-3.5" />
                    </a>
                  </Button>
                )}
                <Button variant="outline" onClick={() => setMainTab('mcp')}>
                  <Plug className="size-4" />
                  <span>{t('effAi.ai.tabMcp')}</span>
                </Button>
              </div>
            </CardContent>
          </Card>
        ) : (
          <div className="space-y-4">
            {/* Scope + Mode + Quota Bar */}
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-card p-3">
              <div className="flex flex-wrap items-center gap-2">
                <div className="inline-flex rounded-lg border bg-muted/50 p-0.5">
                  <button
                    type="button"
                    onClick={() => setKnowledgeMode('ask')}
                    data-testid="ai-mode-ask"
                    className={cn(
                      'inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-all cursor-pointer',
                      knowledgeMode === 'ask'
                        ? 'bg-background text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    <Bot className="size-3.5" />
                    <span>{t('effAi.ai.modeAsk')}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setKnowledgeMode('search')}
                    data-testid="ai-mode-search"
                    className={cn(
                      'inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-all cursor-pointer',
                      knowledgeMode === 'search'
                        ? 'bg-background text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    <Search className="size-3.5" />
                    <span>{t('effAi.ai.modeSearch')}</span>
                  </button>
                </div>

                <Select value={spaceScope} onValueChange={setSpaceScope}>
                  <SelectTrigger className="h-8 w-52 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{t('effAi.common.allSpaces')}</SelectItem>
                    {spaces.map((sp) => (
                      <SelectItem key={sp.spaceId} value={sp.spaceId}>
                        {sp.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              {/* Daily Quota Meter */}
              {usage && (
                <div
                  className="flex items-center gap-3 rounded-lg border bg-muted/30 px-3 py-1.5 text-xs"
                  data-testid="ai-quota-meter"
                >
                  <Gauge className="size-3.5 text-primary" />
                  <div className="space-y-1">
                    <div className="flex items-center gap-2 tabular-nums">
                      <span className="font-medium text-foreground">
                        {usage.dailyQuota > 0
                          ? t('effAi.ai.quotaUsed', {
                              used: usage.totalTokens.toLocaleString(),
                              quota: usage.dailyQuota.toLocaleString(),
                            })
                          : t('effAi.ai.quotaUnlimited', {
                              used: usage.totalTokens.toLocaleString(),
                            })}
                      </span>
                      <span className="text-muted-foreground">
                        · {t('effAi.ai.quotaRequests', { count: usage.requests })}
                      </span>
                    </div>
                    {usage.dailyQuota > 0 && (
                      <div className="h-1.5 w-40 overflow-hidden rounded-full bg-muted">
                        <div
                          className={cn(
                            'h-full rounded-full transition-all',
                            quotaPct >= 90 ? 'bg-destructive' : 'bg-primary',
                          )}
                          style={{ width: `${quotaPct}%` }}
                        />
                      </div>
                    )}
                  </div>
                </div>
              )}
            </div>

            {knowledgeMode === 'ask' ? (
              /* RAG Chat Interface */
              <div className="flex flex-col gap-3">
                <div className="min-h-[380px] space-y-4 rounded-2xl border bg-card p-5">
                  {messages.length === 0 ? (
                    <div className="flex min-h-[320px] flex-col items-center justify-center gap-4 text-center">
                      <span className="flex size-12 items-center justify-center rounded-2xl bg-primary/10 text-primary">
                        <Bot className="size-6" />
                      </span>
                      <div className="max-w-md space-y-1">
                        <p className="text-sm font-semibold text-foreground">
                          {t('effAi.ai.emptyChatTitle')}
                        </p>
                        <p className="text-xs leading-relaxed text-muted-foreground">
                          {t('effAi.ai.emptyChatDesc')}
                        </p>
                      </div>
                      <div className="flex flex-wrap justify-center gap-2">
                        {(['starter1', 'starter2', 'starter3'] as const).map((k) => {
                          const promptText = t(`effAi.ai.${k}`)
                          return (
                            <button
                              key={k}
                              type="button"
                              onClick={(e) => handleAskSubmit(e, promptText)}
                              className="rounded-xl border bg-muted/40 px-3 py-2 text-xs font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5 cursor-pointer"
                            >
                              {promptText}
                            </button>
                          )
                        })}
                      </div>
                    </div>
                  ) : (
                    <div className="space-y-4">
                      <div className="flex justify-end">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-7 gap-1 text-xs text-muted-foreground"
                          onClick={() => setMessages([])}
                        >
                          <Trash2 className="size-3" />
                          <span>{t('effAi.ai.clearChat')}</span>
                        </Button>
                      </div>

                      {messages.map((m) => (
                        <div
                          key={m.id}
                          className={cn(
                            'rounded-2xl p-4 text-sm',
                            m.role === 'user'
                              ? 'ml-auto max-w-[82%] bg-primary text-primary-foreground'
                              : 'mr-auto max-w-[92%] border bg-muted/30 text-foreground',
                          )}
                        >
                          {m.role === 'user' ? (
                            <p className="whitespace-pre-wrap">{m.content}</p>
                          ) : (
                            <div className="space-y-3">
                              <div className="prose prose-sm dark:prose-invert max-w-none break-words [&_a]:text-primary [&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-muted [&_pre]:p-3">
                                <ReactMarkdown remarkPlugins={[remarkGfm]}>
                                  {m.content}
                                </ReactMarkdown>
                              </div>

                              {m.citations && m.citations.length > 0 && (
                                <div className="space-y-2 border-t pt-3">
                                  <p className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                                    {t('effAi.ai.citationsHeading')}
                                  </p>
                                  <div className="grid gap-2 sm:grid-cols-2">
                                    {m.citations.map((c) => (
                                      <Link
                                        key={`${c.spaceId}-${c.nodeId}-${c.index}`}
                                        href={`/s/${encodeURIComponent(c.spaceId)}/${encodeURIComponent(c.nodeId)}`}
                                        className="group flex flex-col gap-1 rounded-xl border bg-background p-2.5 text-left transition-colors hover:border-primary/40 hover:bg-primary/[0.03]"
                                      >
                                        <div className="flex items-center justify-between gap-2">
                                          <span className="flex min-w-0 items-center gap-1.5 text-xs font-semibold text-primary">
                                            <FileText className="size-3.5 shrink-0" />
                                            <span className="truncate">
                                              [{c.index}] {c.title}
                                            </span>
                                          </span>
                                          {typeof c.score === 'number' && c.score > 0 && (
                                            <span className="shrink-0 text-[10px] text-muted-foreground tabular-nums">
                                              {t('effAi.ai.relevanceScore', {
                                                pct: Math.round(Math.min(1, c.score) * 100),
                                              })}
                                            </span>
                                          )}
                                        </div>
                                        {c.snippet && (
                                          <p className="line-clamp-2 text-[11px] text-muted-foreground">
                                            {c.snippet}
                                          </p>
                                        )}
                                      </Link>
                                    ))}
                                  </div>
                                </div>
                              )}

                              {(m.model || (m.tokens ?? 0) > 0) && (
                                <div className="flex items-center gap-2 text-[10px] text-muted-foreground tabular-nums">
                                  {m.model && <span>{m.model}</span>}
                                  {(m.tokens ?? 0) > 0 && <span>· {m.tokens} tokens</span>}
                                </div>
                              )}
                            </div>
                          )}
                        </div>
                      ))}

                      {askMut.isPending && (
                        <div className="mr-auto flex items-center gap-2 rounded-2xl border bg-muted/30 px-4 py-3 text-xs text-muted-foreground">
                          <Loader2 className="size-4 animate-spin text-primary" />
                          <span>{t('common.loading')}</span>
                        </div>
                      )}
                    </div>
                  )}
                </div>

                <form onSubmit={(e) => handleAskSubmit(e)} className="flex gap-2">
                  <Textarea
                    value={question}
                    onChange={(e) => setQuestion(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.nativeEvent.isComposing || e.keyCode === 229) return
                      if (e.key === 'Enter' && !e.shiftKey) {
                        e.preventDefault()
                        handleAskSubmit(e)
                      }
                    }}
                    rows={2}
                    placeholder={t('effAi.ai.askPlaceholder')}
                    disabled={askMut.isPending}
                    className="flex-1 text-sm"
                    data-testid="ai-ask-input"
                  />
                  <Button
                    type="submit"
                    disabled={askMut.isPending || !question.trim()}
                    className="h-auto gap-1.5 px-5"
                    data-testid="ai-ask-submit"
                  >
                    {askMut.isPending ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <Send className="size-4" />
                    )}
                    <span>{t('effAi.ai.askSubmit')}</span>
                  </Button>
                </form>
              </div>
            ) : (
              /* Hybrid Semantic Search Mode */
              <div className="space-y-4">
                <form onSubmit={handleSearchSubmit} className="flex gap-2">
                  <Input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    }}
                    placeholder={t('effAi.ai.searchPlaceholder')}
                    className="h-10 flex-1"
                    data-testid="ai-semantic-search-input"
                  />
                  <Button
                    type="submit"
                    disabled={searchMut.isPending || !searchQuery.trim()}
                    className="h-10 gap-1.5 px-5"
                  >
                    {searchMut.isPending ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <Search className="size-4" />
                    )}
                    <span>{t('effAi.ai.searchBtn')}</span>
                  </Button>
                </form>

                {searchHits === null ? (
                  <Card className="border-dashed">
                    <CardContent className="flex flex-col items-center justify-center gap-2 py-14 text-center">
                      <Search className="size-8 text-primary/40" />
                      <p className="text-sm font-semibold">{t('effAi.ai.searchEmptyTitle')}</p>
                      <p className="max-w-md text-xs text-muted-foreground">
                        {t('effAi.ai.searchEmptyDesc')}
                      </p>
                    </CardContent>
                  </Card>
                ) : searchHits.length === 0 ? (
                  <Card>
                    <CardContent className="py-12 text-center text-sm text-muted-foreground">
                      {t('effAi.ai.searchNoHits')}
                    </CardContent>
                  </Card>
                ) : (
                  <div className="space-y-2.5" data-testid="ai-semantic-search-results">
                    {searchHits.map((hit, idx) => (
                      <Link
                        key={`${hit.spaceId}-${hit.nodeId}-${idx}`}
                        href={`/s/${encodeURIComponent(hit.spaceId)}/${encodeURIComponent(hit.nodeId)}`}
                        className="group block rounded-xl border bg-card p-4 transition-all hover:border-primary/40 hover:shadow-xs"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex min-w-0 items-center gap-2">
                            <FileText className="size-4 shrink-0 text-primary" />
                            <span className="truncate text-sm font-semibold group-hover:text-primary">
                              {hit.title}
                            </span>
                            {spaceNameMap.get(hit.spaceId) && (
                              <Badge variant="secondary" className="text-[10px]">
                                {spaceNameMap.get(hit.spaceId)}
                              </Badge>
                            )}
                          </div>
                          <div className="flex items-center gap-1.5 text-[11px] tabular-nums">
                            {typeof hit.vectorScore === 'number' && hit.vectorScore > 0 && (
                              <Badge variant="outline">
                                {t('effAi.ai.vectorBadge', {
                                  pct: Math.round(Math.min(1, hit.vectorScore) * 100),
                                })}
                              </Badge>
                            )}
                            {typeof hit.keywordScore === 'number' && hit.keywordScore > 0 && (
                              <Badge variant="outline">
                                {t('effAi.ai.keywordBadge', {
                                  pct: Math.round(Math.min(1, hit.keywordScore) * 100),
                                })}
                              </Badge>
                            )}
                          </div>
                        </div>
                        {hit.snippet && (
                          <p className="mt-1.5 line-clamp-3 text-xs leading-relaxed text-muted-foreground">
                            {hit.snippet}
                          </p>
                        )}
                      </Link>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        )
      ) : (
        /* TAB 2: Visual External Agent (MCP) Connection Center */
        <div className="space-y-5" data-testid="mcp-hub-panel">
          <div className="grid gap-5 lg:grid-cols-2">
            {/* Step 1: Token Issuance / Existing PAT */}
            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-base">
                  <KeyRound className="size-4 text-primary" />
                  <span>{t('effAi.ai.mcp.step1Title')}</span>
                </CardTitle>
                <CardDescription>{t('effAi.ai.mcp.step1Desc')}</CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                <div className="inline-flex rounded-lg border bg-muted/50 p-0.5">
                  <button
                    type="button"
                    onClick={() => setTokenMode('mint')}
                    className={cn(
                      'h-7 rounded-md px-3 text-xs font-medium transition-all cursor-pointer',
                      tokenMode === 'mint'
                        ? 'bg-background text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {t('effAi.ai.mcp.modeMint')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setTokenMode('existing')}
                    className={cn(
                      'h-7 rounded-md px-3 text-xs font-medium transition-all cursor-pointer',
                      tokenMode === 'existing'
                        ? 'bg-background text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {t('effAi.ai.mcp.modeExisting')}
                  </button>
                </div>

                {tokenMode === 'mint' ? (
                  <div className="space-y-4">
                    <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_120px]">
                      <div className="space-y-1.5">
                        <Label htmlFor="mcp-token-name">{t('effAi.ai.mcp.tokenNameLabel')}</Label>
                        <Input
                          id="mcp-token-name"
                          value={tokenName}
                          onChange={(e) => setTokenName(e.target.value)}
                          placeholder={t('effAi.ai.mcp.tokenNameDefault')}
                          className="h-9 text-xs"
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label>{t('effAi.ai.mcp.expiryLabel')}</Label>
                        <Select value={expiryDays} onValueChange={setExpiryDays}>
                          <SelectTrigger className="h-9 text-xs">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="30">{t('effAi.common.days', { count: 30 })}</SelectItem>
                            <SelectItem value="90">{t('effAi.common.days', { count: 90 })}</SelectItem>
                            <SelectItem value="180">{t('effAi.common.days', { count: 180 })}</SelectItem>
                            <SelectItem value="365">{t('effAi.common.days', { count: 365 })}</SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                    </div>

                    <div className="space-y-2">
                      <Label>{t('effAi.ai.mcp.scopesLabel')}</Label>
                      <div className="space-y-1.5 rounded-xl border bg-muted/20 p-3">
                        {MCP_SCOPE_OPTIONS.map((opt) => {
                          const checked = selectedScopes.includes(opt.scope)
                          return (
                            <label
                              key={opt.scope}
                              className="flex cursor-pointer items-center gap-2 text-xs"
                            >
                              <Checkbox
                                checked={checked}
                                disabled={opt.required}
                                onCheckedChange={() => toggleScope(opt.scope, opt.required)}
                              />
                              <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
                                {opt.scope}
                              </code>
                              <span className="text-muted-foreground">{t(opt.labelKey)}</span>
                            </label>
                          )
                        })}
                      </div>
                    </div>

                    {spaces.length > 0 && (
                      <div className="space-y-1.5">
                        <Label>{t('effAi.ai.mcp.spaceRestrictLabel')}</Label>
                        <p className="text-[11px] text-muted-foreground">
                          {t('effAi.ai.mcp.spaceRestrictHint')}
                        </p>
                        <div className="max-h-32 space-y-1.5 overflow-y-auto rounded-xl border bg-muted/20 p-2.5">
                          {spaces.map((sp) => {
                            const checked = allowedSpaceIds.includes(sp.spaceId)
                            return (
                              <label
                                key={sp.spaceId}
                                className="flex cursor-pointer items-center gap-2 text-xs"
                              >
                                <Checkbox
                                  checked={checked}
                                  onCheckedChange={(v) =>
                                    setAllowedSpaceIds((prev) =>
                                      v
                                        ? [...prev, sp.spaceId]
                                        : prev.filter((id) => id !== sp.spaceId),
                                    )
                                  }
                                />
                                <span className="truncate">{sp.name}</span>
                              </label>
                            )
                          })}
                        </div>
                      </div>
                    )}

                    <Button
                      onClick={() => mintMut.mutate()}
                      disabled={mintMut.isPending}
                      className="w-full gap-1.5"
                      data-testid="mcp-mint-token-btn"
                    >
                      {mintMut.isPending ? (
                        <Loader2 className="size-4 animate-spin" />
                      ) : (
                        <KeyRound className="size-4" />
                      )}
                      <span>{t('effAi.ai.mcp.mintBtn')}</span>
                    </Button>

                    {mintedToken && (
                      <div className="space-y-1.5 rounded-xl border border-emerald-500/35 bg-emerald-500/10 p-3">
                        <p className="flex items-center gap-1.5 text-xs font-medium text-emerald-800 dark:text-emerald-300">
                          <ShieldCheck className="size-4 shrink-0" />
                          <span>{t('effAi.ai.mcp.mintedNotice')}</span>
                        </p>
                        <div className="flex items-center gap-2">
                          <code className="min-w-0 flex-1 truncate rounded-md bg-background/80 px-2.5 py-1.5 font-mono text-[11px]">
                            {mintedToken}
                          </code>
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-8 shrink-0 gap-1 text-xs"
                            onClick={() =>
                              void handleCopy(
                                mintedToken,
                                'minted-token',
                                'effAi.ai.mcp.copiedTokenToast',
                              )
                            }
                          >
                            {copiedId === 'minted-token' ? (
                              <Check className="size-3.5 text-emerald-600" />
                            ) : (
                              <Copy className="size-3.5" />
                            )}
                            <span>
                              {copiedId === 'minted-token'
                                ? t('effAi.ai.mcp.copiedBtn')
                                : t('common.copy')}
                            </span>
                          </Button>
                        </div>
                      </div>
                    )}
                  </div>
                ) : (
                  <div className="space-y-2">
                    <Label htmlFor="mcp-existing-pat">
                      {t('effAi.ai.mcp.existingTokenLabel')}
                    </Label>
                    <Input
                      id="mcp-existing-pat"
                      type="password"
                      value={existingToken}
                      onChange={(e) => setExistingToken(e.target.value)}
                      placeholder={t('effAi.ai.mcp.existingTokenPlaceholder')}
                      className="font-mono text-xs"
                    />
                  </div>
                )}
              </CardContent>
            </Card>

            {/* Step 2: Ready-to-Copy Client Config Snippets */}
            <Card className="flex flex-col">
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-base">
                  <Terminal className="size-4 text-primary" />
                  <span>{t('effAi.ai.mcp.step2Title')}</span>
                </CardTitle>
                <CardDescription>
                  {t('effAi.ai.mcp.step2Desc', { url: endpointUrl })}
                </CardDescription>
              </CardHeader>
              <CardContent className="flex flex-1 flex-col gap-3">
                <div className="flex items-center justify-between gap-2 rounded-lg border bg-muted/35 px-3 py-2 text-xs">
                  <span className="shrink-0 font-medium text-muted-foreground">
                    {t('effAi.ai.mcp.endpointLabel')}
                  </span>
                  <code className="min-w-0 flex-1 truncate font-mono text-[11px]">
                    {endpointUrl}
                  </code>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-6 px-2 text-xs"
                    onClick={() =>
                      void handleCopy(endpointUrl, 'endpoint', 'effAi.common.copySuccess')
                    }
                  >
                    {copiedId === 'endpoint' ? (
                      <Check className="size-3.5 text-emerald-600" />
                    ) : (
                      <Copy className="size-3.5" />
                    )}
                  </Button>
                </div>

                <Tabs
                  value={mcpClientTab}
                  onValueChange={(v) => setMcpClientTab(v as McpClientKind)}
                  className="flex flex-1 flex-col"
                >
                  <TabsList className="grid w-full grid-cols-2 sm:grid-cols-4">
                    <TabsTrigger value="claude" className="text-xs">
                      {t('effAi.ai.mcp.clientClaude')}
                    </TabsTrigger>
                    <TabsTrigger value="cursor" className="text-xs">
                      {t('effAi.ai.mcp.clientCursor')}
                    </TabsTrigger>
                    <TabsTrigger value="antigravity" className="text-xs">
                      {t('effAi.ai.mcp.clientAntigravity')}
                    </TabsTrigger>
                    <TabsTrigger value="generic" className="text-xs">
                      {t('effAi.ai.mcp.clientGeneric')}
                    </TabsTrigger>
                  </TabsList>

                  {(['claude', 'cursor', 'antigravity', 'generic'] as McpClientKind[]).map(
                    (clientKey) => (
                      <TabsContent key={clientKey} value={clientKey} className="flex-1 space-y-2.5">
                        <pre className="max-h-72 overflow-auto rounded-xl border bg-muted/40 p-3.5 font-mono text-[11px] leading-relaxed">
                          {activeConfigSnippet}
                        </pre>
                        <Button
                          variant="default"
                          size="sm"
                          className="w-full gap-1.5"
                          data-testid={`mcp-copy-config-${clientKey}`}
                          onClick={() =>
                            void handleCopy(
                              activeConfigSnippet,
                              `cfg-${clientKey}`,
                              'effAi.ai.mcp.copiedToast',
                            )
                          }
                        >
                          {copiedId === `cfg-${clientKey}` ? (
                            <Check className="size-4" />
                          ) : (
                            <Copy className="size-4" />
                          )}
                          <span>
                            {copiedId === `cfg-${clientKey}`
                              ? t('effAi.ai.mcp.copiedBtn')
                              : t('effAi.ai.mcp.copyConfigBtn')}
                          </span>
                        </Button>
                      </TabsContent>
                    ),
                  )}
                </Tabs>
              </CardContent>
            </Card>
          </div>

          {/* Step 3: Live MCP Tool Call Audit Log Table */}
          <Card data-testid="mcp-audit-logs-card">
            <CardHeader className="flex-row flex-wrap items-center justify-between gap-2 space-y-0">
              <div>
                <CardTitle className="text-base">{t('effAi.ai.mcp.step3Title')}</CardTitle>
                <CardDescription>{t('effAi.ai.mcp.step3Desc')}</CardDescription>
              </div>
              <Button
                variant="outline"
                size="sm"
                onClick={() => void mcpLogsQ.refetch()}
                disabled={mcpLogsQ.isFetching}
              >
                <RefreshCw
                  className={cn('size-3.5', mcpLogsQ.isFetching && 'animate-spin')}
                />
                <span>{t('effAi.common.refresh')}</span>
              </Button>
            </CardHeader>
            <CardContent>
              {mcpLogsQ.isLoading ? (
                <div className="flex justify-center py-10">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : (mcpLogsQ.data ?? []).length === 0 ? (
                <p className="rounded-xl border border-dashed py-10 text-center text-xs text-muted-foreground">
                  {t('effAi.ai.mcp.logsEmpty')}
                </p>
              ) : (
                <div className="overflow-x-auto rounded-xl border">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b bg-muted/40 text-muted-foreground">
                      <tr>
                        <th className="px-3.5 py-2.5 font-medium">{t('effAi.ai.mcp.colTool')}</th>
                        <th className="px-3.5 py-2.5 font-medium">{t('effAi.ai.mcp.colTarget')}</th>
                        <th className="px-3.5 py-2.5 font-medium">
                          {t('effAi.ai.mcp.colDuration')}
                        </th>
                        <th className="px-3.5 py-2.5 font-medium">{t('effAi.ai.mcp.colStatus')}</th>
                        <th className="px-3.5 py-2.5 text-right font-medium">
                          {t('effAi.ai.mcp.colTime')}
                        </th>
                      </tr>
                    </thead>
                    <tbody className="divide-y">
                      {(mcpLogsQ.data ?? []).map((log) => {
                        const statusLower = (log.status || '').toLowerCase()
                        const badgeVariant =
                          statusLower === 'ok'
                            ? 'success'
                            : statusLower === 'denied'
                              ? 'warning'
                              : 'destructive'
                        const statusLabel =
                          statusLower === 'ok'
                            ? t('effAi.ai.mcp.statusOk')
                            : statusLower === 'denied'
                              ? t('effAi.ai.mcp.statusDenied')
                              : t('effAi.ai.mcp.statusError')
                        const docHref =
                          log.spaceId && log.nodeId
                            ? `/s/${encodeURIComponent(log.spaceId)}/${encodeURIComponent(log.nodeId)}`
                            : null

                        return (
                          <tr key={log.logId} className="hover:bg-muted/30">
                            <td className="px-3.5 py-2.5 font-mono font-medium text-foreground">
                              {log.toolName}
                            </td>
                            <td className="max-w-xs px-3.5 py-2.5">
                              <div className="flex items-center gap-2">
                                <span className="truncate text-muted-foreground">
                                  {log.summary ||
                                    (log.spaceId ? spaceNameMap.get(log.spaceId) || log.spaceId : '—')}
                                </span>
                                {docHref && (
                                  <Link
                                    href={docHref}
                                    className="shrink-0 text-primary hover:underline"
                                  >
                                    <ExternalLink className="size-3" />
                                  </Link>
                                )}
                              </div>
                            </td>
                            <td className="px-3.5 py-2.5 font-mono text-muted-foreground tabular-nums">
                              {log.durationMs}ms
                            </td>
                            <td className="px-3.5 py-2.5">
                              <Badge variant={badgeVariant}>{statusLabel}</Badge>
                            </td>
                            <td className="px-3.5 py-2.5 text-right text-muted-foreground tabular-nums">
                              {formatRelativeTime(log.createdAt, i18n.language)}
                            </td>
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      )}
    </div>
  )
}
