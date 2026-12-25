import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import type { Editor } from '@tiptap/react'
import { ArrowDown, ArrowUp, Replace, Search, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

export interface WysiwygFindReplaceBarProps {
  editor: Editor | null
  open: boolean
  onClose: () => void
}

interface TextMatchRange {
  from: number
  to: number
}

function findTextMatches(editor: Editor, query: string, caseSensitive: boolean): TextMatchRange[] {
  if (!query) return []
  const needle = caseSensitive ? query : query.toLowerCase()
  const matches: TextMatchRange[] = []
  editor.state.doc.descendants((node, pos) => {
    if (!node.isText || !node.text) return
    const hay = caseSensitive ? node.text : node.text.toLowerCase()
    let idx = hay.indexOf(needle)
    while (idx !== -1) {
      matches.push({ from: pos + idx, to: pos + idx + query.length })
      idx = hay.indexOf(needle, idx + Math.max(1, query.length))
    }
  })
  return matches
}

export function WysiwygFindReplaceBar({ editor, open, onClose }: WysiwygFindReplaceBarProps) {
  const { t } = useTranslation('editor')
  const subheaderRoot = useLayoutPortalsStore((s) => s.subheaderRoot)
  const [query, setQuery] = useState('')
  const [replacement, setReplacement] = useState('')
  const [caseSensitive, setCaseSensitive] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)
  const [docTick, setDocTick] = useState(0)
  const findInputRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => {
    if (!open) return
    window.requestAnimationFrame(() => {
      findInputRef.current?.focus()
      findInputRef.current?.select()
    })
  }, [open])

  useEffect(() => {
    if (!editor || !open) return
    const onUpdate = () => setDocTick((n) => n + 1)
    editor.on('update', onUpdate)
    return () => {
      editor.off('update', onUpdate)
    }
  }, [editor, open])

  const matches = useMemo(() => {
    void docTick
    if (!editor || !open || !query) return []
    return findTextMatches(editor, query, caseSensitive)
  }, [editor, open, query, caseSensitive, docTick])

  const safeIndex = matches.length > 0 ? Math.min(activeIndex, matches.length - 1) : 0

  const jumpToMatch = useCallback(
    (index: number) => {
      if (!editor || matches.length === 0) return
      const normalized = ((index % matches.length) + matches.length) % matches.length
      setActiveIndex(normalized)
      const target = matches[normalized]
      if (!target) return
      editor.chain().setTextSelection(target).scrollIntoView().run()
    },
    [editor, matches],
  )

  const handleReplaceOne = () => {
    if (!editor || matches.length === 0) return
    const target = matches[safeIndex]
    if (!target) return
    editor
      .chain()
      .focus()
      .insertContentAt({ from: target.from, to: target.to }, replacement)
      .run()
    setDocTick((n) => n + 1)
  }

  const handleReplaceAll = () => {
    if (!editor || matches.length === 0) return
    // Replace from bottom to top so earlier document positions stay valid
    const tr = editor.state.tr
    for (let i = matches.length - 1; i >= 0; i--) {
      const m = matches[i]!
      tr.insertText(replacement, m.from, m.to)
    }
    editor.view.dispatch(tr)
    setActiveIndex(0)
    setDocTick((n) => n + 1)
  }

  const handleClose = () => {
    onClose()
    window.requestAnimationFrame(() => editor?.commands.focus())
  }

  if (!open || !editor) return null

  const barNode = (
    <div
      role="search"
      aria-label={t('wysiwygToolbar.findReplace')}
      data-testid="wysiwyg-find-replace-bar"
      className="flex flex-wrap items-center gap-2 border-b border-border/70 bg-popover/95 px-3 py-1.5 text-xs shadow-xs backdrop-blur-sm sm:px-4"
    >
      <div className="flex items-center gap-1.5">
        <div className="relative flex items-center">
          <Search className="pointer-events-none absolute left-2 size-3.5 text-muted-foreground" />
          <Input
            ref={findInputRef}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setActiveIndex(0)
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Enter') {
                e.preventDefault()
                jumpToMatch(e.shiftKey ? safeIndex - 1 : safeIndex + 1)
              } else if (e.key === 'Escape') {
                e.preventDefault()
                handleClose()
              }
            }}
            placeholder={t('wysiwygFind.findPlaceholder')}
            aria-label={t('wysiwygFind.findPlaceholder')}
            className="h-7 w-44 pl-7 pr-2 text-xs sm:w-52"
            data-testid="wysiwyg-find-input"
          />
        </div>

        <button
          type="button"
          onClick={() => setCaseSensitive((v) => !v)}
          aria-pressed={caseSensitive}
          title={t('wysiwygFind.matchCase')}
          className={`inline-flex h-7 items-center rounded border px-1.5 font-mono text-[11px] transition-colors ${
            caseSensitive
              ? 'border-primary/50 bg-primary/15 font-semibold text-primary'
              : 'border-border/70 text-muted-foreground hover:bg-muted hover:text-foreground'
          }`}
        >
          Aa
        </button>

        <span
          className="min-w-[48px] text-center text-[11px] tabular-nums text-muted-foreground"
          data-testid="wysiwyg-find-count"
        >
          {query
            ? matches.length > 0
              ? `${safeIndex + 1} / ${matches.length}`
              : t('wysiwygFind.noMatches')
            : ''}
        </span>

        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="h-7 w-7"
          disabled={matches.length === 0}
          onClick={() => jumpToMatch(safeIndex - 1)}
          aria-label={t('wysiwygFind.prev')}
          title={t('wysiwygFind.prev')}
        >
          <ArrowUp className="size-3.5" />
        </Button>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="h-7 w-7"
          disabled={matches.length === 0}
          onClick={() => jumpToMatch(safeIndex + 1)}
          aria-label={t('wysiwygFind.next')}
          title={t('wysiwygFind.next')}
        >
          <ArrowDown className="size-3.5" />
        </Button>
      </div>

      <div className="flex items-center gap-1.5">
        <div className="relative flex items-center">
          <Replace className="pointer-events-none absolute left-2 size-3.5 text-muted-foreground" />
          <Input
            value={replacement}
            onChange={(e) => setReplacement(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Enter') {
                e.preventDefault()
                handleReplaceOne()
              } else if (e.key === 'Escape') {
                e.preventDefault()
                handleClose()
              }
            }}
            placeholder={t('wysiwygFind.replacePlaceholder')}
            aria-label={t('wysiwygFind.replacePlaceholder')}
            className="h-7 w-36 pl-7 pr-2 text-xs sm:w-44"
            data-testid="wysiwyg-replace-input"
          />
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 px-2 text-xs"
          disabled={matches.length === 0}
          onClick={handleReplaceOne}
          data-testid="wysiwyg-replace-one-btn"
        >
          {t('wysiwygFind.replaceOne')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 px-2 text-xs"
          disabled={matches.length === 0}
          onClick={handleReplaceAll}
          data-testid="wysiwyg-replace-all-btn"
        >
          {t('wysiwygFind.replaceAll')}
        </Button>
      </div>

      <Button
        type="button"
        size="icon"
        variant="ghost"
        className="ml-auto h-7 w-7 text-muted-foreground hover:text-foreground"
        onClick={handleClose}
        aria-label={t('linkPicker.close')}
        data-testid="wysiwyg-find-close-btn"
      >
        <X className="size-3.5" />
      </Button>
    </div>
  )

  if (subheaderRoot) {
    return createPortal(barNode, subheaderRoot)
  }
  return barNode
}
