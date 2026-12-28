'use client'

import {
  FloatingPortal,
  autoUpdate,
  flip,
  offset,
  shift,
  useFloating,
  type VirtualElement,
} from '@floating-ui/react'
import type { Editor } from '@tiptap/react'
import { Check, Clock, User, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn, formatRelativeTime } from '@/lib/utils'
import { acceptSuggestionAt, rejectSuggestionAt } from '../extensions/SuggestingPlugin'

export interface InlineSuggestionBubbleProps {
  editor: Editor | null
  editable: boolean
  onResolveSuggestion?: (
    action: 'accept' | 'reject',
    suggestionId: string,
    kind: 'suggestionInsert' | 'suggestionDelete',
  ) => void
}

interface ActiveSuggestionState {
  kind: 'suggestionInsert' | 'suggestionDelete'
  suggestionId: string
  author: string
  timestamp: string
  range: { from: number; to: number }
  rect: DOMRect
}

function findMarkRangeAtPos(
  editor: Editor,
  pos: number,
  markName: 'suggestionInsert' | 'suggestionDelete',
): { from: number; to: number; suggestionId: string; author: string; timestamp: string } | null {
  const { doc, schema } = editor.state
  const markType = schema.marks[markName]
  if (!markType) return null

  const clamped = Math.max(0, Math.min(pos, doc.content.size))
  const $pos = doc.resolve(clamped)
  const parentStart = $pos.start()
  const parentEnd = $pos.end()

  const foundMark =
    ($pos.nodeAfter?.isText ? markType.isInSet($pos.nodeAfter.marks) : null) ??
    ($pos.nodeBefore?.isText ? markType.isInSet($pos.nodeBefore.marks) : null)

  if (!foundMark) return null

  const suggestionId = String(foundMark.attrs.suggestionId ?? 'draft')
  const author = String(foundMark.attrs.author ?? '')
  const timestamp = String(foundMark.attrs.timestamp ?? '')

  let from = clamped
  let to = clamped

  doc.nodesBetween(parentStart, parentEnd, (node, nodePos) => {
    if (!node.isText) return
    const m = markType.isInSet(node.marks)
    if (!m) return
    const sameGroup =
      suggestionId && suggestionId !== 'draft'
        ? m.attrs.suggestionId === suggestionId
        : nodePos <= clamped && nodePos + node.nodeSize >= clamped
    if (!sameGroup) return
    const segFrom = nodePos
    const segTo = nodePos + node.nodeSize
    if (segFrom <= to && segTo >= from) {
      from = Math.min(from, segFrom)
      to = Math.max(to, segTo)
    } else if (segFrom <= clamped && segTo >= clamped) {
      from = Math.min(from, segFrom)
      to = Math.max(to, segTo)
    }
  })

  if (from >= to) {
    if ($pos.nodeAfter?.isText && markType.isInSet($pos.nodeAfter.marks)) {
      from = clamped
      to = clamped + $pos.nodeAfter.nodeSize
    } else if ($pos.nodeBefore?.isText && markType.isInSet($pos.nodeBefore.marks)) {
      from = clamped - $pos.nodeBefore.nodeSize
      to = clamped
    }
  }

  return from < to ? { from, to, suggestionId, author, timestamp } : null
}

function getMountedEditorDom(editor: Editor | null): HTMLElement | null {
  if (!editor || editor.isDestroyed) return null
  try {
    const view = editor.view
    return view?.dom instanceof HTMLElement ? view.dom : null
  } catch {
    return null
  }
}

function getDomRectForRange(editor: Editor, from: number, to: number): DOMRect | null {
  if (editor.isDestroyed) return null
  try {
    const start = editor.view.coordsAtPos(from)
    const end = editor.view.coordsAtPos(Math.max(from, to))
    const left = Math.min(start.left, end.left)
    const right = Math.max(start.right, end.right, left + 16)
    const top = Math.min(start.top, end.top)
    const bottom = Math.max(start.bottom, end.bottom, top + 16)
    return new DOMRect(left, top, right - left, bottom - top)
  } catch {
    return null
  }
}

export function InlineSuggestionBubble({
  editor,
  editable,
  onResolveSuggestion,
}: InlineSuggestionBubbleProps) {
  const { t, i18n } = useTranslation('kanri')
  const [active, setActive] = useState<ActiveSuggestionState | null>(null)
  const hideTimerRef = useRef<number | null>(null)
  const pointerInsideBubbleRef = useRef(false)

  const clearHideTimer = useCallback(() => {
    if (hideTimerRef.current !== null) {
      window.clearTimeout(hideTimerRef.current)
      hideTimerRef.current = null
    }
  }, [])

  const scheduleHide = useCallback(() => {
    clearHideTimer()
    hideTimerRef.current = window.setTimeout(() => {
      if (!pointerInsideBubbleRef.current) {
        setActive(null)
      }
    }, 180)
  }, [clearHideTimer])

  const { refs, floatingStyles } = useFloating({
    open: Boolean(active),
    placement: 'top',
    middleware: [offset(8), flip({ padding: 8 }), shift({ padding: 8 })],
    whileElementsMounted: autoUpdate,
  })

  useEffect(() => {
    if (!active) return
    const virtualEl: VirtualElement = {
      getBoundingClientRect: () => active.rect,
    }
    refs.setPositionReference(virtualEl)
  }, [active, refs])

  // Track cursor placement inside suggestionInsert / suggestionDelete marks
  useEffect(() => {
    if (!editor || editor.isDestroyed) return

    const syncFromSelection = () => {
      if (editor.isDestroyed) return
      const { from } = editor.state.selection
      const ins = findMarkRangeAtPos(editor, from, 'suggestionInsert')
      if (ins) {
        const rect = getDomRectForRange(editor, ins.from, ins.to)
        if (rect) {
          clearHideTimer()
          setActive({
            kind: 'suggestionInsert',
            suggestionId: ins.suggestionId,
            author: ins.author,
            timestamp: ins.timestamp,
            range: { from: ins.from, to: ins.to },
            rect,
          })
          return
        }
      }

      const del = findMarkRangeAtPos(editor, from, 'suggestionDelete')
      if (del) {
        const rect = getDomRectForRange(editor, del.from, del.to)
        if (rect) {
          clearHideTimer()
          setActive({
            kind: 'suggestionDelete',
            suggestionId: del.suggestionId,
            author: del.author,
            timestamp: del.timestamp,
            range: { from: del.from, to: del.to },
            rect,
          })
          return
        }
      }

      if (!pointerInsideBubbleRef.current) {
        setActive(null)
      }
    }

    editor.on('selectionUpdate', syncFromSelection)
    editor.on('transaction', syncFromSelection)
    return () => {
      editor.off('selectionUpdate', syncFromSelection)
      editor.off('transaction', syncFromSelection)
    }
  }, [editor, clearHideTimer])

  // Track pointer hover over <ins[data-suggestion-id]> or <del[data-suggestion-id]>
  useEffect(() => {
    if (!editor || editor.isDestroyed) return
    let activeDom: HTMLElement | null = null

    const onMouseOver = (event: MouseEvent) => {
      if (editor.isDestroyed) return
      const target = event.target as HTMLElement | null
      const markEl = target?.closest<HTMLElement>(
        'ins[data-suggestion-id], del[data-suggestion-id]',
      )
      if (!markEl) return

      clearHideTimer()
      const kind: 'suggestionInsert' | 'suggestionDelete' =
        markEl.tagName.toLowerCase() === 'del' ? 'suggestionDelete' : 'suggestionInsert'

      let pos: number
      try {
        pos = editor.view.posAtDOM(markEl, 0)
      } catch {
        return
      }

      const found = findMarkRangeAtPos(editor, pos, kind)
      const rect = markEl.getBoundingClientRect()
      setActive({
        kind,
        suggestionId:
          found?.suggestionId || markEl.getAttribute('data-suggestion-id') || 'draft',
        author: found?.author || markEl.getAttribute('data-suggestion-author') || '',
        timestamp:
          found?.timestamp || markEl.getAttribute('data-suggestion-timestamp') || '',
        range: found ? { from: found.from, to: found.to } : { from: pos, to: pos + 1 },
        rect,
      })
    }

    const onMouseOut = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      const markEl = target?.closest<HTMLElement>(
        'ins[data-suggestion-id], del[data-suggestion-id]',
      )
      if (!markEl) return
      scheduleHide()
    }

    const attach = () => {
      if (activeDom || editor.isDestroyed) return
      const dom = getMountedEditorDom(editor)
      if (!dom) return
      activeDom = dom
      dom.addEventListener('mouseover', onMouseOver)
      dom.addEventListener('mouseout', onMouseOut)
    }

    attach()
    editor.on('mount', attach)
    return () => {
      editor.off('mount', attach)
      if (activeDom) {
        activeDom.removeEventListener('mouseover', onMouseOver)
        activeDom.removeEventListener('mouseout', onMouseOut)
        activeDom = null
      }
      clearHideTimer()
    }
  }, [editor, clearHideTimer, scheduleHide])

  const handleAccept = useCallback(() => {
    if (!editor || editor.isDestroyed || !active || !editable) return
    const ok = acceptSuggestionAt(editor, active.suggestionId, active.kind, active.range)
    if (ok) {
      onResolveSuggestion?.('accept', active.suggestionId, active.kind)
      setActive(null)
    }
  }, [editor, active, editable, onResolveSuggestion])

  const handleReject = useCallback(() => {
    if (!editor || editor.isDestroyed || !active || !editable) return
    const ok = rejectSuggestionAt(editor, active.suggestionId, active.kind, active.range)
    if (ok) {
      onResolveSuggestion?.('reject', active.suggestionId, active.kind)
      setActive(null)
    }
  }, [editor, active, editable, onResolveSuggestion])

  if (!active) return null

  const isInsert = active.kind === 'suggestionInsert'
  const relativeTime = active.timestamp
    ? formatRelativeTime(active.timestamp, i18n.language)
    : ''

  return (
    <FloatingPortal>
      <div
        ref={refs.setFloating}
        style={floatingStyles}
        data-testid="cloud-doc-inline-suggestion-bubble"
        onMouseEnter={() => {
          pointerInsideBubbleRef.current = true
          clearHideTimer()
        }}
        onMouseLeave={() => {
          pointerInsideBubbleRef.current = false
          scheduleHide()
        }}
        className="z-50 flex items-center gap-2 rounded-xl border-0 bg-(--dkf-acrylic-bg-1,var(--popover)) px-2.5 py-1.5 text-xs text-popover-foreground shadow-(--dkf-shadow-float,0_12px_32px_-8px_rgba(15,23,42,0.18)) ring-1 ring-black/[0.06] backdrop-blur-xl dark:ring-white/[0.08]"
      >
        <span
          className={cn(
            'inline-flex items-center rounded-md px-1.5 py-0.5 text-[11px] font-semibold',
            isInsert
              ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
              : 'bg-rose-500/15 text-rose-700 dark:text-rose-300',
          )}
        >
          {isInsert
            ? t('cloudDocs.suggestions.inlineInsert', { defaultValue: 'Insert' })
            : t('cloudDocs.suggestions.inlineDelete', { defaultValue: 'Delete' })}
        </span>

        <div className="flex items-center gap-1.5 text-muted-foreground">
          <span className="inline-flex items-center gap-1 font-medium text-foreground">
            <User className="size-3 text-muted-foreground" />
            <span className="max-w-[110px] truncate">
              {active.author ||
                t('cloudDocs.suggestions.anonymousAuthor', { defaultValue: 'Collaborator' })}
            </span>
          </span>
          {relativeTime && (
            <span className="inline-flex items-center gap-0.5 text-[11px] opacity-80">
              <Clock className="size-3" />
              <span>{relativeTime}</span>
            </span>
          )}
        </div>

        {editable && (
          <div className="ml-1 flex items-center gap-1 border-l border-border/60 pl-2">
            <button
              type="button"
              onMouseDown={(e) => {
                e.preventDefault()
                e.stopPropagation()
              }}
              onClick={handleAccept}
              className="inline-flex items-center gap-1 rounded-md bg-emerald-500/14 px-2 py-1 text-[11px] font-semibold text-emerald-700 transition-colors hover:bg-emerald-500/24 dark:text-emerald-300"
              title={t('cloudDocs.suggestions.accept')}
            >
              <Check className="size-3" />
              <span>{t('cloudDocs.suggestions.accept')}</span>
            </button>

            <button
              type="button"
              onMouseDown={(e) => {
                e.preventDefault()
                e.stopPropagation()
              }}
              onClick={handleReject}
              className="inline-flex items-center gap-1 rounded-md bg-rose-500/14 px-2 py-1 text-[11px] font-semibold text-rose-700 transition-colors hover:bg-rose-500/24 dark:text-rose-300"
              title={t('cloudDocs.suggestions.reject')}
            >
              <X className="size-3" />
              <span>{t('cloudDocs.suggestions.reject')}</span>
            </button>
          </div>
        )}
      </div>
    </FloatingPortal>
  )
}
