'use client'

import { Check, GitPullRequestArrow, Loader2, Undo2, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { mapApiError } from '@/lib/api'
import { formatRelativeTime } from '@/lib/utils'
import {
  createDocSuggestion,
  decideDocSuggestion,
  listDocSuggestions,
  resolveUserCards,
  type DirectoryUserCard,
  type DocSuggestion,
} from '../api'

export interface TrackChangesDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId: string
  canEdit: boolean
  myAccountId?: string
  initialQuote?: string
  onAcceptReplace?: (quote: string, proposedText: string) => void
  onOpenCountChange?: (openCount: number) => void
}

export function TrackChangesDrawer({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  canEdit,
  myAccountId,
  initialQuote = '',
  onAcceptReplace,
  onOpenCountChange,
}: TrackChangesDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const [items, setItems] = useState<DocSuggestion[]>([])
  const [users, setUsers] = useState<Record<string, DirectoryUserCard>>({})
  const [loading, setLoading] = useState(false)
  const [quote, setQuote] = useState(initialQuote)
  const [proposedText, setProposedText] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (initialQuote) setQuote(initialQuote)
  }, [initialQuote])

  const loadSuggestions = useCallback(async () => {
    if (!spaceId || !nodeId) return
    setLoading(true)
    try {
      const list = await listDocSuggestions(spaceId, nodeId)
      setItems(list)
      onOpenCountChange?.(list.filter((s) => s.status === 'open').length)
      const authorIds = list.map((s) => s.authorAccountId).filter(Boolean)
      if (authorIds.length > 0) {
        const resolved = await resolveUserCards(authorIds).catch(() => ({}))
        setUsers((prev) => ({ ...prev, ...resolved }))
      }
    } catch {
      // Ignore if suggestions endpoint not enabled
    } finally {
      setLoading(false)
    }
  }, [spaceId, nodeId, onOpenCountChange])

  useEffect(() => {
    void loadSuggestions()
  }, [loadSuggestions])

  useEffect(() => {
    if (open) void loadSuggestions()
  }, [open, loadSuggestions])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!quote.trim() && !proposedText.trim()) return
    setSubmitting(true)
    try {
      const created = await createDocSuggestion(spaceId, nodeId, {
        quote: quote.trim(),
        proposedText: proposedText.trim(),
      })
      setItems((prev) => {
        const next = [created, ...prev]
        onOpenCountChange?.(next.filter((s) => s.status === 'open').length)
        return next
      })
      setQuote('')
      setProposedText('')
      toast.success(t('cloudDocs.suggestions.submittedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleAction = async (sug: DocSuggestion, action: 'accept' | 'reject' | 'withdraw') => {
    try {
      const updated = await decideDocSuggestion(spaceId, nodeId, sug.suggestionId, action)
      setItems((prev) => {
        const next = prev.map((it) => (it.suggestionId === sug.suggestionId ? updated : it))
        onOpenCountChange?.(next.filter((s) => s.status === 'open').length)
        return next
      })
      if (action === 'accept') {
        onAcceptReplace?.(sug.quote, sug.proposedText)
        toast.success(t('cloudDocs.suggestions.acceptedToast'))
      } else if (action === 'reject') {
        toast.success(t('cloudDocs.suggestions.rejectedToast'))
      } else {
        toast.success(t('cloudDocs.suggestions.withdrawnToast'))
      }
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const statusLabel = (st: string) => {
    switch (st) {
      case 'accepted':
        return t('cloudDocs.suggestions.statusAccepted')
      case 'rejected':
        return t('cloudDocs.suggestions.statusRejected')
      case 'withdrawn':
        return t('cloudDocs.suggestions.statusWithdrawn')
      default:
        return t('cloudDocs.suggestions.statusOpen')
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="right"
        className="flex w-full max-w-md flex-col p-0"
        data-testid="cloud-doc-suggestions-drawer"
      >
        <SheetHeader className="border-b px-5 py-4">
          <SheetTitle className="flex items-center gap-2 text-base">
            <GitPullRequestArrow className="size-4 text-primary" />
            <span>{t('cloudDocs.suggestions.title')}</span>
          </SheetTitle>
        </SheetHeader>

        <div className="flex-1 space-y-4 overflow-y-auto p-5">
          {/* Propose suggestion form */}
          <form
            onSubmit={(e) => void handleSubmit(e)}
            className="space-y-2.5 rounded-xl border bg-muted/20 p-3.5"
          >
            <p className="text-xs font-semibold text-foreground">
              {t('cloudDocs.suggestions.proposeTitle')}
            </p>
            <Textarea
              value={quote}
              onChange={(e) => setQuote(e.target.value)}
              placeholder={t('cloudDocs.suggestions.quotePlaceholder')}
              rows={2}
              className="bg-background text-xs"
            />
            <Textarea
              value={proposedText}
              onChange={(e) => setProposedText(e.target.value)}
              placeholder={t('cloudDocs.suggestions.proposedPlaceholder')}
              rows={2}
              className="bg-background text-xs"
            />
            <Button
              type="submit"
              size="sm"
              disabled={submitting || (!quote.trim() && !proposedText.trim())}
              className="h-8 w-full text-xs"
            >
              {submitting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
              {t('cloudDocs.suggestions.submit')}
            </Button>
          </form>

          {loading ? (
            <div className="flex justify-center py-8 text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
            </div>
          ) : items.length === 0 ? (
            <p className="py-8 text-center text-xs text-muted-foreground">
              {t('cloudDocs.suggestions.empty')}
            </p>
          ) : (
            <div className="space-y-2.5">
              {items.map((sug) => {
                const author = users[sug.authorAccountId]
                const authorName =
                  author?.nickname || author?.username || sug.authorAccountId.slice(0, 8)
                return (
                  <div
                    key={sug.suggestionId}
                    className="space-y-2 rounded-xl border bg-card p-3.5 text-xs"
                  >
                    <div className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                      <span className="font-medium text-foreground">{authorName}</span>
                      <span>{formatRelativeTime(sug.createdAt, i18n.language)}</span>
                    </div>

                    {sug.quote && (
                      <p className="rounded bg-rose-500/10 px-2.5 py-1.5 text-rose-700 line-through dark:text-rose-300">
                        {sug.quote}
                      </p>
                    )}
                    {sug.proposedText && (
                      <p className="rounded bg-emerald-500/10 px-2.5 py-1.5 text-emerald-700 dark:text-emerald-300">
                        {sug.proposedText}
                      </p>
                    )}

                    {sug.status === 'open' ? (
                      <div className="flex items-center justify-end gap-1.5 pt-1">
                        {myAccountId && sug.authorAccountId === myAccountId && (
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 gap-1 px-2 text-xs text-muted-foreground"
                            onClick={() => void handleAction(sug, 'withdraw')}
                          >
                            <Undo2 className="size-3" />
                            {t('cloudDocs.suggestions.withdraw')}
                          </Button>
                        )}
                        {canEdit && (
                          <>
                            <Button
                              type="button"
                              size="sm"
                              className="h-7 gap-1 px-2.5 text-xs"
                              onClick={() => void handleAction(sug, 'accept')}
                            >
                              <Check className="size-3" />
                              {t('cloudDocs.suggestions.accept')}
                            </Button>
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              className="h-7 gap-1 px-2 text-xs"
                              onClick={() => void handleAction(sug, 'reject')}
                            >
                              <X className="size-3" />
                              {t('cloudDocs.suggestions.reject')}
                            </Button>
                          </>
                        )}
                      </div>
                    ) : (
                      <Badge
                        variant={sug.status === 'accepted' ? 'default' : 'secondary'}
                        className="text-[10px]"
                      >
                        {statusLabel(sug.status)}
                      </Badge>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
