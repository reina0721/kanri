'use client'

import './i18n'
import { useState } from 'react'
import { Link } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import {
  Check,
  FileText,
  Loader2,
  Send,
  Sparkles,
  Tag,
  Wand2,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { nodesAPI } from '@/lib/api'
import { mapApiError } from '@/lib/api/errors'
import { cn } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { aiAskRag, aiEditorAssist, getMyAiUsage, patchNodeMetadata } from './api'
import { hasCapability, type AiAskResponse, type SpaceNode } from './types'

export interface NodeAiCopilotPanelProps {
  spaceId: string
  node: SpaceNode
  onNodeUpdated?: (node: SpaceNode) => void
}

export function NodeAiCopilotPanel({ spaceId, node, onNodeUpdated }: NodeAiCopilotPanelProps) {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const aiCfg = siteConfig.ai

  const [question, setQuestion] = useState('')
  const [asking, setAsking] = useState(false)
  const [answer, setAnswer] = useState<AiAskResponse | null>(null)

  const [assisting, setAssisting] = useState<'summarize' | 'suggest_tags' | null>(null)
  const [summaryText, setSummaryText] = useState('')
  const [suggestedTags, setSuggestedTags] = useState<string[]>([])
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  const [applyingTags, setApplyingTags] = useState(false)

  const canEdit =
    !node.effectiveCapabilities ||
    node.effectiveCapabilities.length === 0 ||
    hasCapability(node.effectiveCapabilities, 'edit')

  const usageQ = useQuery({
    queryKey: ['ai-usage-me'],
    queryFn: ({ signal }) => getMyAiUsage(signal),
    enabled: Boolean(aiCfg.enabled),
    staleTime: 30_000,
    retry: false,
  })

  const usage = usageQ.data
  const quotaPct =
    usage && usage.dailyQuota > 0
      ? Math.min(100, Math.round((usage.totalTokens / usage.dailyQuota) * 100))
      : 0

  if (!aiCfg.enabled) {
    return (
      <div className="flex flex-col items-center justify-center p-8 text-center text-xs text-muted-foreground">
        <Sparkles className="mb-2 size-6 opacity-40" />
        <p>{t('ai.aiDisabledHint')}</p>
      </div>
    )
  }

  const handleAsk = async (e?: React.FormEvent) => {
    e?.preventDefault()
    const q = question.trim()
    if (!q || asking) return
    setAsking(true)
    try {
      const res = await aiAskRag({ question: q, spaceId })
      setAnswer(res)
      void queryClient.invalidateQueries({ queryKey: ['ai-usage-me'] })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setAsking(false)
    }
  }

  const loadNodeContentForAssist = async (): Promise<string | null> => {
    if (node.kind !== 'file') {
      toast.info(t('ai.noDocContent'))
      return null
    }
    try {
      const res = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const text = (res.content ?? '').trim()
      if (!text) {
        toast.info(t('ai.noDocContent'))
        return null
      }
      return text
    } catch {
      toast.info(t('ai.noDocContent'))
      return null
    }
  }

  const handleSummarize = async () => {
    if (assisting) return
    setAssisting('summarize')
    try {
      const content = await loadNodeContentForAssist()
      if (!content) return
      const res = await aiEditorAssist({ action: 'summarize', content })
      setSummaryText(res.result || '')
      void queryClient.invalidateQueries({ queryKey: ['ai-usage-me'] })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setAssisting(null)
    }
  }

  const handleSuggestTags = async () => {
    if (assisting) return
    setAssisting('suggest_tags')
    try {
      const content = await loadNodeContentForAssist()
      if (!content) return
      const res = await aiEditorAssist({ action: 'suggest_tags', content })
      const parsed =
        res.tags && res.tags.length > 0
          ? res.tags
          : (res.result || '')
              .split(/[,，\n#]+/)
              .map((s) => s.trim())
              .filter(Boolean)
      const unique = Array.from(new Set(parsed)).slice(0, 10)
      setSuggestedTags(unique)
      setSelectedTags(unique)
      void queryClient.invalidateQueries({ queryKey: ['ai-usage-me'] })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setAssisting(null)
    }
  }

  const handleApplyTags = async () => {
    if (selectedTags.length === 0 || applyingTags) return
    setApplyingTags(true)
    try {
      const merged = Array.from(new Set([...(node.tags ?? []), ...selectedTags]))
      const updated = await patchNodeMetadata(spaceId, node.nodeId, { tags: merged })
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId] })
      onNodeUpdated?.(updated)
      toast.success(t('ai.tagsApplied', { count: selectedTags.length }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setApplyingTags(false)
    }
  }

  return (
    <div className="flex h-full flex-col" data-testid="node-ai-copilot-panel">
      <Tabs defaultValue="assist" className="flex min-h-0 flex-1 flex-col">
        <div className="border-b px-3.5 py-2">
          <TabsList className="grid w-full grid-cols-2">
            <TabsTrigger value="assist" className="text-xs" data-testid="ai-tab-assist">
              {t('ai.assistTab')}
            </TabsTrigger>
            <TabsTrigger
              value="ask"
              className="text-xs"
              disabled={!aiCfg.ragEnabled}
              data-testid="ai-tab-ask"
            >
              {t('ai.askTab')}
            </TabsTrigger>
          </TabsList>
        </div>

        {/* One-Click Document Assist */}
        <TabsContent value="assist" className="mt-0 flex-1 space-y-4 overflow-y-auto p-3.5 text-xs">
          <div className="grid grid-cols-1 gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={Boolean(assisting) || !aiCfg.editorAssistEnabled}
              onClick={() => void handleSummarize()}
              className="justify-start gap-2 text-xs"
              data-testid="ai-summarize-btn"
            >
              {assisting === 'summarize' ? (
                <Loader2 className="size-3.5 animate-spin text-primary" />
              ) : (
                <Wand2 className="size-3.5 text-primary" />
              )}
              <span>{t('ai.summarizeDoc')}</span>
            </Button>

            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={Boolean(assisting) || !aiCfg.editorAssistEnabled}
              onClick={() => void handleSuggestTags()}
              className="justify-start gap-2 text-xs"
              data-testid="ai-suggest-tags-btn"
            >
              {assisting === 'suggest_tags' ? (
                <Loader2 className="size-3.5 animate-spin text-primary" />
              ) : (
                <Tag className="size-3.5 text-primary" />
              )}
              <span>{t('ai.suggestTags')}</span>
            </Button>
          </div>

          {summaryText && (
            <div
              className="space-y-1.5 rounded-xl border bg-muted/20 p-3"
              data-testid="ai-summary-result"
            >
              <p className="flex items-center gap-1.5 font-semibold text-foreground">
                <Sparkles className="size-3.5 text-primary" />
                <span>{t('ai.summaryResultTitle')}</span>
              </p>
              <div className="prose prose-xs dark:prose-invert max-w-none leading-relaxed text-foreground">
                <ReactMarkdown remarkPlugins={[remarkGfm]}>{summaryText}</ReactMarkdown>
              </div>
            </div>
          )}

          {suggestedTags.length > 0 && (
            <div
              className="space-y-2.5 rounded-xl border bg-muted/20 p-3"
              data-testid="ai-suggested-tags-box"
            >
              <p className="font-semibold text-foreground">{t('ai.suggestedTagsTitle')}</p>
              <div className="flex flex-wrap gap-1.5">
                {suggestedTags.map((tg) => {
                  const active = selectedTags.includes(tg)
                  return (
                    <button
                      key={tg}
                      type="button"
                      onClick={() =>
                        setSelectedTags((prev) =>
                          active ? prev.filter((x) => x !== tg) : [...prev, tg],
                        )
                      }
                      className={cn(
                        'inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] transition-colors',
                        active
                          ? 'border-primary bg-primary text-primary-foreground'
                          : 'border-border bg-background text-muted-foreground hover:border-primary/40',
                      )}
                    >
                      {active && <Check className="size-2.5" />}
                      <span>{tg}</span>
                    </button>
                  )
                })}
              </div>
              {canEdit && (
                <Button
                  type="button"
                  size="sm"
                  disabled={applyingTags || selectedTags.length === 0}
                  onClick={() => void handleApplyTags()}
                  className="w-full gap-1.5 text-xs"
                  data-testid="ai-apply-tags-btn"
                >
                  {applyingTags ? (
                    <Loader2 className="size-3.5 animate-spin" />
                  ) : (
                    <Tag className="size-3.5" />
                  )}
                  <span>{t('ai.applyTags')}</span>
                </Button>
              )}
            </div>
          )}
        </TabsContent>

        {/* Space-Scoped RAG Ask */}
        <TabsContent value="ask" className="mt-0 flex flex-1 flex-col overflow-hidden text-xs">
          <div className="flex-1 space-y-3 overflow-y-auto p-3.5">
            {asking ? (
              <div className="flex items-center gap-2 rounded-xl border bg-muted/20 p-4 text-muted-foreground">
                <Loader2 className="size-4 animate-spin text-primary" />
                <span>{t('ai.asking')}</span>
              </div>
            ) : answer ? (
              <div className="space-y-3">
                <div className="rounded-xl border bg-card p-3 leading-relaxed">
                  <div className="prose prose-xs dark:prose-invert max-w-none">
                    <ReactMarkdown remarkPlugins={[remarkGfm]}>{answer.answer}</ReactMarkdown>
                  </div>
                </div>

                {answer.citations && answer.citations.length > 0 && (
                  <div className="space-y-1.5">
                    <p className="font-semibold text-muted-foreground">{t('ai.citationsTitle')}</p>
                    {answer.citations.map((cit, idx) => (
                      <Link
                        key={`${cit.spaceId}-${cit.nodeId}-${idx}`}
                        href={`/s/${encodeURIComponent(cit.spaceId)}/${encodeURIComponent(cit.nodeId)}`}
                        className="flex flex-col gap-0.5 rounded-lg border bg-muted/20 p-2 transition-colors hover:border-primary/40 hover:bg-muted/40"
                      >
                        <span className="flex items-center gap-1.5 font-medium text-foreground">
                          <FileText className="size-3.5 shrink-0 text-primary" />
                          <span className="truncate">{cit.title || cit.nodeId}</span>
                        </span>
                        {cit.snippet && (
                          <span className="line-clamp-2 pl-5 text-[11px] text-muted-foreground">
                            {cit.snippet}
                          </span>
                        )}
                      </Link>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <div className="flex flex-col items-center justify-center rounded-xl border border-dashed py-10 text-center text-muted-foreground">
                <Sparkles className="mb-2 size-6 opacity-40" />
                <p className="max-w-[240px]">{t('ai.askPlaceholder')}</p>
              </div>
            )}
          </div>

          <form onSubmit={(e) => void handleAsk(e)} className="space-y-2 border-t bg-muted/15 p-3">
            <Textarea
              value={question}
              onChange={(e) => setQuestion(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                  e.preventDefault()
                  void handleAsk()
                }
              }}
              rows={2}
              placeholder={t('ai.askPlaceholder')}
              className="resize-none text-xs"
              data-testid="ai-ask-textarea"
            />
            <div className="flex justify-end">
              <Button
                type="submit"
                size="sm"
                disabled={asking || !question.trim()}
                className="h-7 gap-1.5 text-xs"
                data-testid="ai-ask-submit"
              >
                {asking ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Send className="size-3.5" />
                )}
                <span>{t('ai.askButton')}</span>
              </Button>
            </div>
          </form>
        </TabsContent>
      </Tabs>

      {/* Quota footer */}
      {usage && usage.dailyQuota > 0 && (
        <div className="border-t px-3.5 py-2 text-[11px] text-muted-foreground">
          <div className="mb-1 flex items-center justify-between">
            <span>{t('ai.quotaLabel')}</span>
            <span className="tabular-nums">
              {usage.totalTokens.toLocaleString()} / {usage.dailyQuota.toLocaleString()}
            </span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div
              className="h-full rounded-full bg-primary transition-all"
              style={{ width: `${quotaPct}%` }}
            />
          </div>
        </div>
      )}
    </div>
  )
}
