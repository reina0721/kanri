import { EmployeeProfileCard } from '@/components/EmployeeProfileCard'
import { DockedSidePanel } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import {
  acceptDocSuggestion,
  createDocSuggestion,
  listDocSuggestions,
  rejectDocSuggestion,
  withdrawDocSuggestion,
  type DocSuggestion,
} from '@/lib/api/interactions'
import { formatRelativeTime } from '@/lib/dateLocale'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useSessionStore } from '@/stores/session'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { Check, GitPullRequestArrow, Loader2, Undo2, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface TrackChangesSuggestionsPanelProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId: string
  canEdit: boolean
  initialQuote?: string
  onAcceptReplace?: (quote: string, proposedText: string) => void
}

export function TrackChangesSuggestionsPanel({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  canEdit,
  initialQuote = '',
  onAcceptReplace,
}: TrackChangesSuggestionsPanelProps) {
  const { t, i18n } = useTranslation('kanri')
  const myAccountId = useSessionStore((s) => s.profile?.accountId ?? '')
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const [items, setItems] = useState<DocSuggestion[]>([])
  const [loading, setLoading] = useState(false)
  const [quote, setQuote] = useState(initialQuote)
  const [proposedText, setProposedText] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (initialQuote) setQuote(initialQuote)
  }, [initialQuote])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await listDocSuggestions(spaceId, nodeId)
      const list = Array.isArray(res) ? res : []
      setItems(list)
      const ids = Array.from(new Set(list.map((it) => it.authorAccountId).filter(Boolean)))
      if (ids.length > 0) void resolveIds(ids)
    } catch {
      setItems([])
    } finally {
      setLoading(false)
    }
  }, [spaceId, nodeId, resolveIds])

  useEffect(() => {
    if (open) void load()
  }, [open, load])

  useEffect(() => {
    if (!open) return
    return subscribeRealtimeEventType(/^doc\.suggestions\.updated$/i, () => {
      void load()
    })
  }, [open, load])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!quote.trim() && !proposedText.trim()) return
    setSubmitting(true)
    try {
      const created = await createDocSuggestion(spaceId, nodeId, {
        quote: quote.trim(),
        proposedText: proposedText.trim(),
      })
      setItems((prev) => [created, ...prev])
      setQuote('')
      setProposedText('')
      toast.success(t('feishuCollab.suggestionCreated'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleWithdraw = async (sug: DocSuggestion) => {
    try {
      const updated = await withdrawDocSuggestion(spaceId, nodeId, sug.suggestionId)
      setItems((prev) => prev.map((it) => (it.suggestionId === updated.suggestionId ? updated : it)))
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleDecide = async (sug: DocSuggestion, decision: 'accept' | 'reject') => {
    try {
      const updated =
        decision === 'accept'
          ? await acceptDocSuggestion(spaceId, nodeId, sug.suggestionId)
          : await rejectDocSuggestion(spaceId, nodeId, sug.suggestionId)
      setItems((prev) => prev.map((it) => (it.suggestionId === updated.suggestionId ? updated : it)))
      if (decision === 'accept' && sug.quote && onAcceptReplace) {
        onAcceptReplace(sug.quote, sug.proposedText)
      }
      toast.success(
        decision === 'accept'
          ? t('feishuCollab.suggestionAccepted')
          : t('feishuCollab.suggestionRejected'),
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  return (
    <DockedSidePanel
      open={open}
      onClose={() => onOpenChange(false)}
      aria-label={t('feishuCollab.suggestionsTitle')}
      data-testid="track-changes-panel"
    >
      <div className="flex items-center justify-between border-b px-4 py-3">
        <h2 className="text-sm font-semibold">{t('feishuCollab.suggestionsTitle')}</h2>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-7 w-7"
          onClick={() => onOpenChange(false)}
          aria-label={t('common.close')}
        >
          <X className="size-4" />
        </Button>
      </div>
      <div className="flex h-full flex-col gap-4 p-4 overflow-y-auto">
        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-2.5 rounded-xl border bg-muted/25 p-3">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <GitPullRequestArrow className="size-3.5 text-primary" />
            <span>{t('feishuCollab.proposeEditTitle')}</span>
          </div>
          <Textarea
            value={quote}
            onChange={(e) => setQuote(e.target.value)}
            placeholder={t('feishuCollab.originalQuotePlaceholder')}
            rows={2}
            className="text-xs"
          />
          <Textarea
            value={proposedText}
            onChange={(e) => setProposedText(e.target.value)}
            placeholder={t('feishuCollab.proposedTextPlaceholder')}
            rows={2}
            className="text-xs"
          />
          <Button
            type="submit"
            size="sm"
            disabled={submitting || (!quote.trim() && !proposedText.trim())}
            className="w-full h-8 text-xs"
          >
            {submitting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
            {t('feishuCollab.submitSuggestion')}
          </Button>
        </form>

        {loading ? (
          <div className="flex justify-center py-8 text-muted-foreground">
            <Loader2 className="size-5 animate-spin" />
          </div>
        ) : items.length === 0 ? (
          <p className="py-6 text-center text-xs text-muted-foreground">
            {t('feishuCollab.noSuggestions')}
          </p>
        ) : (
          <div className="space-y-2.5">
            {items.map((sug) => (
              <div key={sug.suggestionId} className="space-y-2 rounded-xl border bg-card p-3 text-xs">
                <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                  <EmployeeProfileCard accountId={sug.authorAccountId}>
                    <span className="font-medium text-foreground hover:text-primary">
                      {usersById[sug.authorAccountId]?.nickname ||
                        usersById[sug.authorAccountId]?.username ||
                        sug.authorAccountId.slice(0, 8)}
                    </span>
                  </EmployeeProfileCard>
                  <span>{formatRelativeTime(sug.createdAt, i18n.language)}</span>
                </div>
                {sug.quote && (
                  <p className="rounded bg-rose-500/10 px-2 py-1 text-rose-700 line-through dark:text-rose-300">
                    {sug.quote}
                  </p>
                )}
                {sug.proposedText && (
                  <p className="rounded bg-emerald-500/10 px-2 py-1 text-emerald-700 dark:text-emerald-300">
                    {sug.proposedText}
                  </p>
                )}
                {sug.status === 'open' ? (
                  <div className="flex items-center justify-end gap-1.5 pt-1">
                    {sug.authorAccountId === myAccountId && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 gap-1 px-2 text-xs text-muted-foreground"
                        onClick={() => void handleWithdraw(sug)}
                      >
                        <Undo2 className="size-3" />
                        {t('interactions.withdraw')}
                      </Button>
                    )}
                    {canEdit && (
                      <>
                        <Button
                          type="button"
                          size="sm"
                          className="h-7 gap-1 px-2 text-xs"
                          onClick={() => void handleDecide(sug, 'accept')}
                        >
                          <Check className="size-3" />
                          {t('feishuCollab.acceptSuggestion')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 px-2 text-xs"
                          onClick={() => void handleDecide(sug, 'reject')}
                        >
                          <X className="size-3" />
                          {t('feishuCollab.rejectSuggestion')}
                        </Button>
                      </>
                    )}
                  </div>
                ) : (
                  <span
                    className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase ${
                      sug.status === 'accepted'
                        ? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
                        : 'bg-muted text-muted-foreground'
                    }`}
                  >
                    {sug.status}
                  </span>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    </DockedSidePanel>
  )
}
