import {
  listDocReactions,
  toggleDocReaction,
  type DocReactionGroup,
} from '@/lib/api/interactions'
import { cn } from '@/lib/utils'
import { useSessionStore } from '@/stores/session'
import { SmilePlus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

const QUICK_EMOJIS = ['👍', '❤️', '🎉', '🚀', '👀', '🔥']

interface DocumentReactionsBarProps {
  spaceId: string
  nodeId: string
}

export function DocumentReactionsBar({ spaceId, nodeId }: DocumentReactionsBarProps) {
  const { t } = useTranslation('kanri')
  const authenticated = Boolean(useSessionStore((s) => s.profile?.accountId))
  const [groups, setGroups] = useState<DocReactionGroup[]>([])
  const [pickerOpen, setPickerOpen] = useState(false)
  const [busyEmoji, setBusyEmoji] = useState<string | null>(null)

  useEffect(() => {
    if (!authenticated) return
    const controller = new AbortController()
    listDocReactions(spaceId, nodeId, controller.signal)
      .then((res) => setGroups(Array.isArray(res) ? res : []))
      .catch(() => {
        // Ignore if interactions not available
      })
    return () => controller.abort()
  }, [spaceId, nodeId, authenticated])

  if (!authenticated) return null

  const handleToggle = async (emoji: string) => {
    setBusyEmoji(emoji)
    setPickerOpen(false)
    try {
      const updated = await toggleDocReaction(spaceId, nodeId, emoji)
      setGroups(Array.isArray(updated) ? updated : [])
    } catch {
      // Ignore transient errors
    } finally {
      setBusyEmoji(null)
    }
  }

  return (
    <div
      className="flex flex-wrap items-center gap-1.5 border-t border-border/50 pt-4 print:hidden"
      data-testid="doc-reactions-bar"
    >
      {groups.map((g) => (
        <button
          key={g.emoji}
          type="button"
          disabled={busyEmoji === g.emoji}
          onClick={() => void handleToggle(g.emoji)}
          data-testid={`reaction-pill-${g.emoji}`}
          className={cn(
            'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition-colors',
            g.meReacted
              ? 'border-primary/40 bg-primary/10 text-primary'
              : 'border-border bg-card text-foreground hover:bg-muted/70',
          )}
        >
          <span>{g.emoji}</span>
          <span className="tabular-nums">{g.count}</span>
        </button>
      ))}

      <div className="relative">
        <button
          type="button"
          onClick={() => setPickerOpen((o) => !o)}
          aria-label={t('feishuCollab.addReaction')}
          data-testid="reaction-picker-trigger"
          className="inline-flex h-7 items-center gap-1 rounded-full border border-dashed border-border/80 px-2.5 text-xs text-muted-foreground transition-colors hover:border-primary/50 hover:text-foreground"
        >
          <SmilePlus className="size-3.5" />
          <span>{t('feishuCollab.addReaction')}</span>
        </button>
        {pickerOpen && (
          <div className="absolute bottom-full left-0 z-20 mb-1.5 flex items-center gap-1 rounded-full border bg-popover p-1.5 shadow-md">
            {QUICK_EMOJIS.map((em) => (
              <button
                key={em}
                type="button"
                onClick={() => void handleToggle(em)}
                className="flex h-7 w-7 items-center justify-center rounded-full text-base transition-transform hover:scale-115 hover:bg-muted"
              >
                {em}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
