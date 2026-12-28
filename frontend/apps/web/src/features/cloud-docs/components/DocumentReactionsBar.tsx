'use client'

import { SmilePlus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'
import { listDocReactions, toggleDocReaction, type DocReactionGroup } from '../api'

const QUICK_EMOJIS = [
  '👍', '❤️', '🎉', '🚀', '👀', '🔥', '✨', '💡',
  '👏', '🙌', '💯', '✅', '🌸', '🎯', '🙏', '😄',
] as const

const KAOMOJI_PRESETS = [
  '(｡･ω･｡)',
  '(≧▽≦)',
  '(๑•̀ㅂ•́)و✧',
  '(ノ´∀｀*)',
  '(´,,•ω•,,)',
  'ヾ(◍°∇°◍)ﾉﾞ',
  '( •̀ ω •́ )y',
  '٩(ˊᗜˋ*)و',
  '(｡•̀ᴗ-)✧',
  '(*^▽^*)',
] as const

export interface DocumentReactionsBarProps {
  spaceId: string
  nodeId: string
  authenticated?: boolean
}

export function DocumentReactionsBar({
  spaceId,
  nodeId,
  authenticated = true,
}: DocumentReactionsBarProps) {
  const { t } = useTranslation('kanri')
  const [groups, setGroups] = useState<DocReactionGroup[]>([])
  const [pickerOpen, setPickerOpen] = useState(false)
  const [busyEmoji, setBusyEmoji] = useState<string | null>(null)

  useEffect(() => {
    if (!authenticated || !spaceId || !nodeId) return
    const controller = new AbortController()
    listDocReactions(spaceId, nodeId, controller.signal)
      .then((res) => setGroups(Array.isArray(res) ? res : []))
      .catch(() => {})
    return () => controller.abort()
  }, [spaceId, nodeId, authenticated])

  if (!authenticated) return null

  const handleToggle = async (emoji: string) => {
    if (busyEmoji) return
    setBusyEmoji(emoji)
    setPickerOpen(false)

    // Optimistic update
    const prev = groups
    setGroups((curr) => {
      const idx = curr.findIndex((g) => g.emoji === emoji)
      if (idx === -1) {
        return [...curr, { emoji, count: 1, accountIds: [], meReacted: true }]
      }
      const existing = curr[idx]!
      const nextCount = existing.meReacted ? existing.count - 1 : existing.count + 1
      if (nextCount <= 0) return curr.filter((_, i) => i !== idx)
      const next = [...curr]
      next[idx] = { ...existing, count: nextCount, meReacted: !existing.meReacted }
      return next
    })

    try {
      const updated = await toggleDocReaction(spaceId, nodeId, emoji)
      if (Array.isArray(updated)) setGroups(updated)
    } catch {
      setGroups(prev)
    } finally {
      setBusyEmoji(null)
    }
  }

  return (
    <div
      className="mt-8 flex flex-wrap items-center gap-1.5 border-t border-border/50 pt-4 print:hidden"
      data-testid="cloud-doc-reactions-bar"
    >
      {groups.map((g) => (
        <button
          key={g.emoji}
          type="button"
          disabled={busyEmoji === g.emoji}
          onClick={() => void handleToggle(g.emoji)}
          className={cn(
            'inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium transition-colors',
            g.meReacted
              ? 'border-primary/45 bg-primary/10 text-primary'
              : 'border-border bg-card text-foreground hover:bg-muted/70',
          )}
        >
          <span>{g.emoji}</span>
          <span className="tabular-nums">{g.count}</span>
        </button>
      ))}

      <Popover open={pickerOpen} onOpenChange={setPickerOpen}>
        <PopoverTrigger asChild>
          <button
            type="button"
            className="inline-flex h-7 items-center gap-1 rounded-full border border-dashed border-border/80 px-2.5 text-xs text-muted-foreground transition-colors hover:border-primary/50 hover:text-foreground"
            data-testid="cloud-doc-reaction-picker-trigger"
          >
            <SmilePlus className="size-3.5" />
            <span>{t('cloudDocs.reactions.add')}</span>
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-72 p-2.5">
          <Tabs defaultValue="emoji">
            <TabsList className="grid h-8 w-full grid-cols-2">
              <TabsTrigger value="emoji" className="text-xs">
                {t('cloudDocs.reactions.emojiTab')}
              </TabsTrigger>
              <TabsTrigger value="kaomoji" className="text-xs">
                {t('cloudDocs.reactions.kaomojiTab')}
              </TabsTrigger>
            </TabsList>

            <TabsContent value="emoji" className="mt-2">
              <div className="grid grid-cols-8 gap-1">
                {QUICK_EMOJIS.map((em) => (
                  <button
                    key={em}
                    type="button"
                    onClick={() => void handleToggle(em)}
                    className="flex size-7 items-center justify-center rounded-md text-base transition-transform hover:scale-110 hover:bg-muted"
                  >
                    {em}
                  </button>
                ))}
              </div>
            </TabsContent>

            <TabsContent value="kaomoji" className="mt-2">
              <div className="grid grid-cols-2 gap-1">
                {KAOMOJI_PRESETS.map((km) => (
                  <button
                    key={km}
                    type="button"
                    onClick={() => void handleToggle(km)}
                    className="rounded-md border border-transparent px-2 py-1 text-center text-xs text-foreground transition-colors hover:border-border hover:bg-muted"
                  >
                    {km}
                  </button>
                ))}
              </div>
            </TabsContent>
          </Tabs>
        </PopoverContent>
      </Popover>
    </div>
  )
}
