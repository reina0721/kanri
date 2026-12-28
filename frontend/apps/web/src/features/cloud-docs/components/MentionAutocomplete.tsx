'use client'

import type { Editor } from '@tiptap/react'
import { Loader2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { resolveApiUrl } from '@/lib/api'
import { searchUserDirectory, type DirectoryUserCard } from '../api'

export interface MentionAutocompleteProps {
  editor: Editor | null
}

interface MentionPos {
  open: boolean
  query: string
  from: number
  to: number
  top: number
  left: number
}

const CLOSED: MentionPos = { open: false, query: '', from: 0, to: 0, top: 0, left: 0 }

export function MentionAutocomplete({ editor }: MentionAutocompleteProps) {
  const { t } = useTranslation('kanri')
  const [pos, setPos] = useState<MentionPos>(CLOSED)
  const [users, setUsers] = useState<DirectoryUserCard[]>([])
  const [loading, setLoading] = useState(false)
  const [selectedIndex, setSelectedIndex] = useState(0)
  const containerRef = useRef<HTMLDivElement | null>(null)

  const close = useCallback(() => setPos(CLOSED), [])

  const insertUser = useCallback(
    (user: DirectoryUserCard) => {
      if (!editor) return
      const label = user.nickname || user.username
      editor
        .chain()
        .focus()
        .deleteRange({ from: pos.from, to: pos.to })
        .insertContent([
          {
            type: 'mentionChip',
            attrs: {
              accountId: user.accountId,
              label,
              username: user.username,
            },
          },
          { type: 'text', text: ' ' },
        ])
        .run()
      close()
    },
    [editor, pos.from, pos.to, close],
  )

  useEffect(() => {
    if (!editor) return
    const checkTrigger = () => {
      if (!editor.isEditable || editor.isActive('codeBlock')) {
        setPos(CLOSED)
        return
      }
      const { selection } = editor.state
      if (!selection.empty) {
        setPos(CLOSED)
        return
      }
      const { $from } = selection
      const textBefore = $from.parent.textBetween(0, $from.parentOffset, '\uFFFC', '\uFFFC')
      const match = /(?:^|\s)@([^\s@]{0,24})$/.exec(textBefore)
      if (!match) {
        setPos(CLOSED)
        return
      }
      const query = match[1] ?? ''
      const to = selection.from
      const from = to - query.length - 1

      try {
        const coords = editor.view.coordsAtPos(to)
        const host = editor.view.dom.closest('[data-cloud-editor-canvas]') as HTMLElement | null
        const hostRect = host?.getBoundingClientRect()
        setPos({
          open: true,
          query,
          from,
          to,
          top: hostRect ? coords.bottom - hostRect.top + 6 : coords.bottom + 6,
          left: hostRect
            ? Math.max(8, Math.min(coords.left - hostRect.left, Math.max(8, hostRect.width - 260)))
            : Math.max(8, coords.left),
        })
      } catch {
        setPos({ open: true, query, from, to, top: 48, left: 16 })
      }
    }

    editor.on('update', checkTrigger)
    editor.on('selectionUpdate', checkTrigger)
    return () => {
      editor.off('update', checkTrigger)
      editor.off('selectionUpdate', checkTrigger)
    }
  }, [editor])

  useEffect(() => {
    if (!pos.open) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      setLoading(true)
      searchUserDirectory({ q: pos.query || undefined, pageSize: 10, signal: controller.signal })
        .then((res) => {
          setUsers(res.items)
          setSelectedIndex(0)
        })
        .catch(() => {
          if (!controller.signal.aborted) setUsers([])
        })
        .finally(() => {
          if (!controller.signal.aborted) setLoading(false)
        })
    }, 140)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [pos.open, pos.query])

  useEffect(() => {
    if (!pos.open || !editor) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        e.stopPropagation()
        setSelectedIndex((i) => (users.length > 0 ? (i + 1) % users.length : 0))
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        e.stopPropagation()
        setSelectedIndex((i) => (users.length > 0 ? (i - 1 + users.length) % users.length : 0))
      } else if (e.key === 'Enter') {
        const chosen = users[selectedIndex]
        if (chosen) {
          e.preventDefault()
          e.stopPropagation()
          insertUser(chosen)
        }
      } else if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        close()
      }
    }
    const onMouseDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        close()
      }
    }
    document.addEventListener('keydown', onKeyDown, true)
    document.addEventListener('mousedown', onMouseDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown, true)
      document.removeEventListener('mousedown', onMouseDown)
    }
  }, [pos.open, editor, users, selectedIndex, insertUser, close])

  if (!pos.open) return null

  return (
    <div
      ref={containerRef}
      role="listbox"
      style={{ top: pos.top, left: pos.left }}
      className="absolute z-50 max-h-64 w-64 overflow-y-auto rounded-xl border border-border bg-popover p-1.5 text-popover-foreground shadow-xl"
      data-testid="cloud-doc-mention-menu"
    >
      {loading ? (
        <div className="flex items-center justify-center gap-2 py-4 text-xs text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin" />
          <span>{t('cloudDocs.mention.loading')}</span>
        </div>
      ) : users.length === 0 ? (
        <p className="px-2 py-4 text-center text-xs text-muted-foreground">
          {t('cloudDocs.mention.empty')}
        </p>
      ) : (
        users.map((user, idx) => {
          const display = user.nickname || user.username
          const active = idx === selectedIndex
          return (
            <button
              key={user.accountId}
              type="button"
              role="option"
              aria-selected={active}
              onMouseEnter={() => setSelectedIndex(idx)}
              onMouseDown={(e) => {
                e.preventDefault()
                insertUser(user)
              }}
              className={`flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left transition-colors ${
                active ? 'bg-primary/12 text-foreground' : 'hover:bg-muted/60'
              }`}
            >
              <Avatar className="size-6 shrink-0">
                {user.avatar && <AvatarImage src={resolveApiUrl(user.avatar)} alt={display} />}
                <AvatarFallback className="text-[10px]">
                  {display[0]?.toUpperCase() || '?'}
                </AvatarFallback>
              </Avatar>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-xs font-medium">{display}</span>
                <span className="block truncate text-[11px] text-muted-foreground">
                  @{user.username}
                  {user.department ? ` · ${user.department}` : ''}
                </span>
              </span>
            </button>
          )
        })
      )}
    </div>
  )
}
