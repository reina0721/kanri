import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import * as directoryAPI from '@/lib/api/directory'
import type { DirectoryUserCard } from '@kanri/contracts-sdk'
import { extractClipboardFiles } from '@/lib/upload/fileDropPaste'
import { cn } from '@/lib/utils'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { detectActiveMention, type ActiveMentionMatch } from './commentUtils'

interface MentionTextareaProps {
  value: string
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
  rows?: number
  className?: string
  autoFocus?: boolean
  onSubmitShortcut?: () => void
  onPasteFiles?: (files: File[]) => void
  'data-testid'?: string
  'aria-label'?: string
}

export function MentionTextarea({
  value,
  onChange,
  placeholder,
  disabled,
  rows = 3,
  className,
  autoFocus,
  onSubmitShortcut,
  onPasteFiles,
  'data-testid': testId,
  'aria-label': ariaLabel,
}: MentionTextareaProps) {
  const { t } = useTranslation('kanri')
  const directorySearchEnabled = useSiteConfigStore(
    (s) => s.config.portal.directorySearchEnabled,
  )
  const textareaRef = useRef<HTMLTextAreaElement | null>(null)
  const [mention, setMention] = useState<ActiveMentionMatch | null>(null)
  const [candidates, setCandidates] = useState<DirectoryUserCard[]>([])
  const [loading, setLoading] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)

  const syncMentionAtCaret = (nextText: string, caretPos: number | null) => {
    if (!directorySearchEnabled || caretPos === null) {
      setMention(null)
      return
    }
    const found = detectActiveMention(nextText, caretPos)
    setMention(found)
    if (!found) {
      setCandidates([])
      setActiveIndex(0)
    }
  }

  useEffect(() => {
    if (!directorySearchEnabled || !mention) {
      setCandidates([])
      setLoading(false)
      return
    }
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      setLoading(true)
      try {
        const res = await directoryAPI.searchUserDirectory({
          q: mention.query,
          page: 1,
          pageSize: 8,
          signal: controller.signal,
        })
        if (!controller.signal.aborted) {
          setCandidates(res.items)
          setActiveIndex(0)
        }
      } catch {
        if (!controller.signal.aborted) {
          setCandidates([])
        }
      } finally {
        if (!controller.signal.aborted) {
          setLoading(false)
        }
      }
    }, 100)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [directorySearchEnabled, mention])

  const insertCandidate = (user: DirectoryUserCard) => {
    if (!mention) return
    const insertion = `@${user.username} `
    const nextValue = value.slice(0, mention.start) + insertion + value.slice(mention.end)
    const nextCaret = mention.start + insertion.length
    onChange(nextValue)
    setMention(null)
    setCandidates([])
    setActiveIndex(0)
    requestAnimationFrame(() => {
      const el = textareaRef.current
      if (el) {
        el.focus()
        el.setSelectionRange(nextCaret, nextCaret)
      }
    })
  }

  const popoverOpen = Boolean(directorySearchEnabled && mention)

  return (
    <div className="relative">
      <Textarea
        ref={textareaRef}
        value={value}
        rows={rows}
        disabled={disabled}
        autoFocus={autoFocus}
        placeholder={placeholder}
        aria-label={ariaLabel}
        data-testid={testId}
        className={cn('resize-none text-sm', className)}
        onChange={(e) => {
          const nextVal = e.target.value
          onChange(nextVal)
          syncMentionAtCaret(nextVal, e.target.selectionStart)
        }}
        onClick={(e) => {
          syncMentionAtCaret(e.currentTarget.value, e.currentTarget.selectionStart)
        }}
        onKeyUp={(e) => {
          if (
            e.key === 'ArrowDown' ||
            e.key === 'ArrowUp' ||
            e.key === 'Enter' ||
            e.key === 'Escape' ||
            e.key === 'Tab'
          ) {
            return
          }
          syncMentionAtCaret(e.currentTarget.value, e.currentTarget.selectionStart)
        }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing || e.keyCode === 229) {
            return
          }
          if (popoverOpen && candidates.length > 0) {
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              setActiveIndex((idx) => (idx + 1) % candidates.length)
              return
            }
            if (e.key === 'ArrowUp') {
              e.preventDefault()
              setActiveIndex((idx) => (idx - 1 + candidates.length) % candidates.length)
              return
            }
            if (e.key === 'Enter' || e.key === 'Tab') {
              e.preventDefault()
              const picked = candidates[activeIndex] ?? candidates[0]
              if (picked) insertCandidate(picked)
              return
            }
          }
          if (popoverOpen && e.key === 'Escape') {
            e.preventDefault()
            e.stopPropagation()
            setMention(null)
            return
          }
          if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && onSubmitShortcut) {
            e.preventDefault()
            onSubmitShortcut()
          }
        }}
        onPaste={(e) => {
          if (!onPasteFiles || disabled) return
          const files = extractClipboardFiles(e.clipboardData)
          if (files.length === 0) return
          e.preventDefault()
          e.stopPropagation()
          onPasteFiles(files)
        }}
        onBlur={() => {
          window.setTimeout(() => {
            setMention(null)
          }, 150)
        }}
      />

      {popoverOpen && (
        <div
          role="listbox"
          aria-label={t('comments.mentionSuggestions')}
          data-testid="mention-popover"
          className="absolute right-0 bottom-full left-0 z-50 mb-1 max-h-56 overflow-y-auto rounded-lg border bg-popover p-1 text-popover-foreground shadow-lg"
        >
          {loading && candidates.length === 0 ? (
            <div className="flex items-center justify-center gap-2 py-3 text-xs text-muted-foreground">
              <Loader2 className="size-3.5 animate-spin" />
              <span>{t('common.loading')}</span>
            </div>
          ) : candidates.length === 0 ? (
            <div className="px-2.5 py-2 text-xs text-muted-foreground">
              {t('comments.mentionNoMatches')}
            </div>
          ) : (
            candidates.map((user, idx) => {
              const displayName = user.nickname?.trim() || user.username
              const active = idx === activeIndex
              return (
                <button
                  key={user.accountId}
                  type="button"
                  role="option"
                  aria-selected={active}
                  data-testid={`mention-option-${user.username}`}
                  className={cn(
                    'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors',
                    active ? 'bg-accent text-accent-foreground' : 'hover:bg-accent/60',
                  )}
                  onMouseDown={(e) => {
                    e.preventDefault()
                    insertCandidate(user)
                  }}
                >
                  <Avatar className="h-6 w-6 shrink-0">
                    {user.avatar && (
                      <AvatarImage src={resolveApiUrl(user.avatar)} alt={displayName} />
                    )}
                    <AvatarFallback className="text-[10px]">
                      {displayName[0]?.toUpperCase() || '?'}
                    </AvatarFallback>
                  </Avatar>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate font-medium">{displayName}</span>
                      <span className="truncate text-[11px] text-muted-foreground">
                        @{user.username}
                      </span>
                    </div>
                    {(user.department || user.jobTitle) && (
                      <p className="truncate text-[10px] text-muted-foreground">
                        {[user.department, user.jobTitle].filter(Boolean).join(' · ')}
                      </p>
                    )}
                  </div>
                </button>
              )
            })
          )}
        </div>
      )}
    </div>
  )
}
