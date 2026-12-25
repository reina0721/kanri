import { Button } from '@kanri/design-system/office'
import { DockedSidePanel } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Progress } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import * as aiAPI from '@/lib/api/ai'
import type { AiAskResponse, AiMyUsage, AiSearchHit } from '@/lib/api/ai'
import { mapApiError } from '@/lib/api/errors'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { FileText, Loader2, Search, Send, Sparkles, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

interface AiAssistantDrawerProps {
  open: boolean
  spaceId?: string | null
  onClose: () => void
}

export function AiAssistantDrawer({ open, spaceId, onClose }: AiAssistantDrawerProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const aiCfg = useSiteConfigStore((s) => s.config.ai)

  const [tab, setTab] = useState<'rag' | 'search'>(aiCfg?.ragEnabled ? 'rag' : 'search')
  const [scopeCurrentSpace, setScopeCurrentSpace] = useState(Boolean(spaceId))

  const [question, setQuestion] = useState('')
  const [asking, setAsking] = useState(false)
  const [answer, setAnswer] = useState<AiAskResponse | null>(null)

  const [searchQuery, setSearchQuery] = useState('')
  const [searching, setSearching] = useState(false)
  const [hits, setHits] = useState<AiSearchHit[]>([])

  const [usage, setUsage] = useState<AiMyUsage | null>(null)

  useEffect(() => {
    if (!open) return
    void aiAPI
      .getMyAiUsage()
      .then(setUsage)
      .catch(() => {})
  }, [open])

  const effectiveSpaceId = scopeCurrentSpace && spaceId ? spaceId : undefined

  const handleAsk = async (e: React.FormEvent) => {
    e.preventDefault()
    const q = question.trim()
    if (!q) return
    setAsking(true)
    try {
      const res = await aiAPI.aiAskRag({ question: q, spaceId: effectiveSpaceId })
      setAnswer(res)
      void aiAPI.getMyAiUsage().then(setUsage).catch(() => {})
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setAsking(false)
    }
  }

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    const q = searchQuery.trim()
    if (!q) return
    setSearching(true)
    try {
      const res = await aiAPI.aiHybridSearch({
        query: q,
        spaceId: effectiveSpaceId,
        limit: 12,
      })
      setHits(res)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSearching(false)
    }
  }

  const openCitation = (sid: string, nid: string) => {
    onClose()
    navigate(`/s/${encodeURIComponent(sid)}/node/${encodeURIComponent(nid)}`)
  }

  const quotaPct =
    usage && usage.dailyQuota > 0
      ? Math.min(100, Math.round((usage.totalTokens / usage.dailyQuota) * 100))
      : 0

  return (
    <DockedSidePanel
      open={open}
      onClose={onClose}
      widthClassName="w-full sm:w-[460px] lg:w-[500px]"
      className="gap-3 p-5"
      aria-label={t('ai.drawerTitle')}
      data-testid="ai-assistant-drawer"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 space-y-0.5">
          <h2 className="flex items-center gap-2 text-base font-semibold tracking-tight">
            <Sparkles className="size-4 shrink-0 text-primary" />
            <span>{t('ai.drawerTitle')}</span>
          </h2>
          <p className="text-xs text-muted-foreground">{t('ai.drawerDesc')}</p>
        </div>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="h-7 w-7 shrink-0"
          onClick={onClose}
          aria-label={t('common.close')}
        >
          <X className="size-4" />
        </Button>
      </div>

        {spaceId && (
          <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
            <input
              type="checkbox"
              checked={scopeCurrentSpace}
              onChange={(e) => setScopeCurrentSpace(e.target.checked)}
            />
            <span>{t('ai.scopeCurrentSpace')}</span>
          </label>
        )}

        <Tabs
          value={tab}
          onValueChange={(v) => setTab(v as 'rag' | 'search')}
          className="flex flex-1 flex-col overflow-hidden"
        >
          <TabsList className="grid w-full grid-cols-2">
            <TabsTrigger
              value="rag"
              disabled={aiCfg?.ragEnabled === false}
              data-testid="ai-tab-rag"
            >
              {t('ai.tabRag')}
            </TabsTrigger>
            <TabsTrigger
              value="search"
              disabled={aiCfg?.semanticSearchEnabled === false}
              data-testid="ai-tab-search"
            >
              {t('ai.tabSemanticSearch')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value="rag" className="flex-1 space-y-4 overflow-y-auto pt-3">
            <form onSubmit={(e) => void handleAsk(e)} className="flex gap-2">
              <Input
                value={question}
                onChange={(e) => setQuestion(e.target.value)}
                placeholder={t('ai.askPlaceholder')}
                aria-label={t('ai.askPlaceholder')}
                data-testid="ai-ask-input"
              />
              <Button
                type="submit"
                disabled={asking || !question.trim()}
                data-testid="ai-ask-submit"
              >
                {asking ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Send className="size-4" />
                )}
              </Button>
            </form>

            {answer && (
              <div className="space-y-3 rounded-xl border bg-muted/20 p-4" data-testid="ai-rag-answer">
                <div className="whitespace-pre-wrap text-sm leading-relaxed">{answer.answer}</div>
                {answer.citations.length > 0 && (
                  <div className="space-y-2 border-t pt-3">
                    <p className="text-xs font-semibold text-muted-foreground">
                      {t('ai.citationsTitle')}
                    </p>
                    <div className="grid gap-2 sm:grid-cols-2">
                      {answer.citations.map((c) => (
                        <button
                          key={`${c.spaceId}-${c.nodeId}-${c.index}`}
                          type="button"
                          onClick={() => openCitation(c.spaceId, c.nodeId)}
                          className="flex flex-col gap-1 rounded-lg border bg-background p-2.5 text-left transition-colors hover:border-primary/60 hover:bg-primary/5"
                          data-testid={`ai-citation-${c.nodeId}`}
                        >
                          <div className="flex items-center gap-1.5 text-xs font-medium">
                            <span className="inline-flex h-4 min-w-4 items-center justify-center rounded bg-primary/15 px-1 font-mono text-[10px] text-primary">
                              {c.index}
                            </span>
                            <FileText className="size-3 shrink-0 text-muted-foreground" />
                            <span className="truncate">{c.title}</span>
                          </div>
                          <p className="line-clamp-2 text-[11px] text-muted-foreground">
                            {c.snippet}
                          </p>
                        </button>
                      ))}
                    </div>
                  </div>
                )}
                <div className="flex flex-wrap gap-3 text-[11px] text-muted-foreground">
                  <span>{answer.model}</span>
                  <span>
                    {t('ai.tokensUsed', {
                      count: answer.promptTokens + answer.completionTokens,
                    })}
                  </span>
                </div>
              </div>
            )}
          </TabsContent>

          <TabsContent value="search" className="flex-1 space-y-4 overflow-y-auto pt-3">
            <form onSubmit={(e) => void handleSearch(e)} className="flex gap-2">
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder={t('ai.searchPlaceholder')}
                aria-label={t('ai.searchPlaceholder')}
                data-testid="ai-search-input"
              />
              <Button
                type="submit"
                disabled={searching || !searchQuery.trim()}
                data-testid="ai-search-submit"
              >
                {searching ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Search className="size-4" />
                )}
              </Button>
            </form>

            {hits.length > 0 ? (
              <div className="space-y-2">
                {hits.map((hit) => (
                  <button
                    key={`${hit.spaceId}-${hit.nodeId}`}
                    type="button"
                    onClick={() => openCitation(hit.spaceId, hit.nodeId)}
                    className="block w-full rounded-lg border p-3 text-left transition-colors hover:border-primary/60 hover:bg-primary/5"
                    data-testid={`ai-search-hit-${hit.nodeId}`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-sm font-medium">{hit.title}</span>
                      <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                        {hit.score.toFixed(3)}
                      </span>
                    </div>
                    <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{hit.snippet}</p>
                  </button>
                ))}
              </div>
            ) : (
              <p className="py-8 text-center text-xs text-muted-foreground">
                {t('ai.searchEmptyHint')}
              </p>
            )}
          </TabsContent>
        </Tabs>

        {usage && (
          <div className="space-y-1 border-t pt-3 text-[11px] text-muted-foreground">
            <div className="flex items-center justify-between">
              <span>{t('ai.dailyQuotaLabel')}</span>
              <span className="font-mono">
                {usage.totalTokens.toLocaleString()} / {usage.dailyQuota.toLocaleString()}
              </span>
            </div>
            <Progress value={quotaPct} className="h-1.5" />
          </div>
        )}
    </DockedSidePanel>
  )
}
