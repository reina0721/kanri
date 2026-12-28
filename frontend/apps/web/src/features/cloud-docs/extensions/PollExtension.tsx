'use client'

import { Node, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'
import { BarChart3, Check, Edit3, Loader2, Plus, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { mapApiError } from '@/lib/api'
import { cn } from '@/lib/utils'
import { getDocPoll, upsertDocPoll, voteDocPoll, type DocPollSummary } from '../api'

export interface PollExtensionOptions {
  spaceId: string
  nodeId: string
}

function PollBlockNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  extension,
}: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const { spaceId, nodeId } = extension.options as PollExtensionOptions
  const pollId = String(node.attrs.pollId || '')
  const initialTitle = String(node.attrs.title || t('cloudDocs.blocks.pollDefaultQuestion'))
  const initialOptions: string[] = Array.isArray(node.attrs.options)
    ? node.attrs.options.map(String)
    : ['Option A', 'Option B']

  const editable = editor.isEditable
  const [summary, setSummary] = useState<DocPollSummary | null>(null)
  const [loading, setLoading] = useState(Boolean(spaceId && nodeId && pollId))
  const [votingKey, setVotingKey] = useState<string | null>(null)
  const [editing, setEditing] = useState(false)
  const [titleDraft, setTitleDraft] = useState(initialTitle)
  const [optionsDraft, setOptionsDraft] = useState<string[]>(initialOptions)
  const [saving, setSaving] = useState(false)

  const loadPoll = useCallback(async () => {
    if (!spaceId || !nodeId || !pollId) {
      setLoading(false)
      return
    }
    try {
      const res = await getDocPoll(spaceId, nodeId, pollId)
      setSummary(res)
      if (res.title) setTitleDraft(res.title)
      if (res.options && res.options.length > 0) setOptionsDraft(res.options)
    } catch {
      // Poll might not yet be persisted on backend until saved
    } finally {
      setLoading(false)
    }
  }, [spaceId, nodeId, pollId])

  useEffect(() => {
    void loadPoll()
  }, [loadPoll])

  const effectiveTitle = summary?.title || initialTitle
  const effectiveOptions =
    summary?.options && summary.options.length > 0 ? summary.options : initialOptions
  const counts = summary?.counts ?? {}
  const totalVotes = summary?.totalVotes ?? 0
  const myOption = summary?.myOption

  const handleVote = async (optionKey: string) => {
    if (!spaceId || !nodeId || !pollId) return
    setVotingKey(optionKey)
    try {
      if (!summary) {
        await upsertDocPoll(spaceId, nodeId, pollId, {
          title: effectiveTitle,
          options: effectiveOptions,
        })
      }
      const next = await voteDocPoll(spaceId, nodeId, pollId, optionKey)
      setSummary(next)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setVotingKey(null)
    }
  }

  const handleSaveConfig = async () => {
    const cleanTitle = titleDraft.trim() || t('cloudDocs.blocks.pollDefaultQuestion')
    const cleanOptions = optionsDraft.map((o) => o.trim()).filter(Boolean)
    if (cleanOptions.length < 2) return
    setSaving(true)
    try {
      updateAttributes({ title: cleanTitle, options: cleanOptions })
      if (spaceId && nodeId && pollId) {
        const res = await upsertDocPoll(spaceId, nodeId, pollId, {
          title: cleanTitle,
          options: cleanOptions,
        })
        setSummary(res)
      }
      setEditing(false)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <NodeViewWrapper
      className="my-4 rounded-xl border border-border/80 bg-card p-4 shadow-xs"
      data-testid="cloud-doc-poll-block"
    >
      <div contentEditable={false} className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="flex size-6 items-center justify-center rounded-md bg-primary/10 text-primary">
              <BarChart3 className="size-3.5" />
            </span>
            <span className="text-sm font-semibold text-foreground">{effectiveTitle}</span>
          </div>
          <div className="flex items-center gap-1">
            <span className="tabular-nums text-xs text-muted-foreground">
              {t('cloudDocs.blocks.pollVotes', { count: totalVotes })}
            </span>
            {editable && !editing && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6 text-muted-foreground"
                onClick={() => {
                  setTitleDraft(effectiveTitle)
                  setOptionsDraft([...effectiveOptions])
                  setEditing(true)
                }}
                aria-label={t('cloudDocs.blocks.pollEdit')}
              >
                <Edit3 className="size-3.5" />
              </Button>
            )}
            {editable && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6 text-muted-foreground hover:text-destructive"
                onClick={() => deleteNode()}
                aria-label={t('cloudDocs.blocks.deleteBlock')}
              >
                <Trash2 className="size-3.5" />
              </Button>
            )}
          </div>
        </div>

        {loading ? (
          <div className="flex items-center justify-center py-4 text-muted-foreground">
            <Loader2 className="size-4 animate-spin" />
          </div>
        ) : editing && editable ? (
          <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
            <Input
              value={titleDraft}
              onChange={(e) => setTitleDraft(e.target.value)}
              placeholder={t('cloudDocs.blocks.pollDefaultQuestion')}
              className="h-8 text-sm font-medium"
            />
            <div className="space-y-1.5">
              {optionsDraft.map((opt, idx) => (
                <div key={idx} className="flex items-center gap-1.5">
                  <Input
                    value={opt}
                    onChange={(e) => {
                      const next = [...optionsDraft]
                      next[idx] = e.target.value
                      setOptionsDraft(next)
                    }}
                    placeholder={t('cloudDocs.blocks.pollOptionPlaceholder')}
                    className="h-8 text-xs"
                  />
                  {optionsDraft.length > 2 && (
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="h-8 w-8 shrink-0 text-muted-foreground"
                      aria-label={t('cloudDocs.blocks.pollRemoveOption')}
                      onClick={() =>
                        setOptionsDraft((prev) => prev.filter((_, i) => i !== idx))
                      }
                    >
                      <X className="size-3.5" />
                    </Button>
                  )}
                </div>
              ))}
            </div>
            <div className="flex items-center justify-between pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 text-xs"
                onClick={() => setOptionsDraft((prev) => [...prev, ''])}
              >
                <Plus className="size-3" />
                {t('cloudDocs.blocks.pollAddOption')}
              </Button>
              <div className="flex items-center gap-1.5">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-7 text-xs"
                  onClick={() => setEditing(false)}
                >
                  {t('common.cancel', { defaultValue: 'Cancel' })}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  className="h-7 gap-1 text-xs"
                  disabled={saving}
                  onClick={() => void handleSaveConfig()}
                >
                  {saving && <Loader2 className="size-3 animate-spin" />}
                  {t('cloudDocs.blocks.pollSave')}
                </Button>
              </div>
            </div>
          </div>
        ) : (
          <div className="space-y-2">
            {effectiveOptions.map((option) => {
              const voteCount = counts[option] ?? 0
              const pct = totalVotes > 0 ? Math.round((voteCount / totalVotes) * 100) : 0
              const isSelected = myOption === option
              return (
                <button
                  key={option}
                  type="button"
                  disabled={votingKey !== null}
                  onClick={() => void handleVote(option)}
                  className={cn(
                    'relative flex w-full items-center justify-between overflow-hidden rounded-lg border px-3 py-2 text-left text-xs transition-colors',
                    isSelected
                      ? 'border-primary/50 bg-primary/[0.06]'
                      : 'border-border/75 bg-background hover:border-primary/35',
                  )}
                >
                  <span
                    className={cn(
                      'pointer-events-none absolute inset-y-0 left-0 transition-all duration-300',
                      isSelected ? 'bg-primary/15' : 'bg-muted/70',
                    )}
                    style={{ width: `${pct}%` }}
                  />
                  <span className="relative flex items-center gap-2 font-medium text-foreground">
                    {isSelected && <Check className="size-3.5 text-primary" />}
                    <span>{option}</span>
                  </span>
                  <span className="relative tabular-nums text-[11px] text-muted-foreground">
                    {voteCount} ({pct}%)
                  </span>
                </button>
              )
            })}
          </div>
        )}
      </div>
    </NodeViewWrapper>
  )
}

const POLL_COMMENT_RE = /^<!--\s*kanri:poll\s+(\{[\s\S]*?\})\s*-->(?:\r?\n|$)/

export const PollBlockExtension = Node.create<PollExtensionOptions>({
  name: 'pollBlock',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 149,

  addOptions() {
    return { spaceId: '', nodeId: '' }
  },

  addAttributes() {
    return {
      pollId: { default: '' },
      title: { default: 'Quick team poll' },
      options: { default: ['Option A', 'Option B'] },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-kanri-poll]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-kanri-poll': 'true' })]
  },

  markdownTokenizer: {
    name: 'pollBlock',
    level: 'block',
    start(src: string) {
      return src.indexOf('<!-- kanri:poll')
    },
    tokenize(src: string) {
      const m = POLL_COMMENT_RE.exec(src)
      if (!m) return undefined
      try {
        const parsed = JSON.parse(m[1]!) as {
          pollId?: string
          title?: string
          options?: string[]
        }
        return {
          type: 'pollBlock',
          raw: m[0],
          pollId: parsed.pollId || `poll-${Date.now()}`,
          title: parsed.title || 'Quick team poll',
          options:
            Array.isArray(parsed.options) && parsed.options.length >= 2
              ? parsed.options
              : ['Option A', 'Option B'],
        }
      } catch {
        return undefined
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { pollId?: string; title?: string; options?: string[] }
    return helpers.createNode('pollBlock', {
      pollId: t.pollId || `poll-${Date.now()}`,
      title: t.title || 'Quick team poll',
      options: t.options || ['Option A', 'Option B'],
    })
  },

  renderMarkdown(node) {
    const payload = {
      pollId: String(node.attrs?.pollId || `poll-${Date.now()}`),
      title: String(node.attrs?.title || 'Quick team poll'),
      options: Array.isArray(node.attrs?.options)
        ? node.attrs.options.map(String)
        : ['Option A', 'Option B'],
    }
    return `<!-- kanri:poll ${JSON.stringify(payload)} -->`
  },

  addNodeView() {
    return ReactNodeViewRenderer(PollBlockNodeView)
  },
})
