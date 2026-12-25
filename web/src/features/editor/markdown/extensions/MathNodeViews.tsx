import { Button } from '@kanri/design-system/office'
import { NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import katex from 'katex'
import { Check, Sigma, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

function useKatexRender(
  hostRef: React.RefObject<HTMLElement | null>,
  latex: string,
  displayMode: boolean,
): string | null {
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const el = hostRef.current
    if (!el) return
    const trimmed = latex.trim()
    if (!trimmed) {
      el.replaceChildren()
      setError(null)
      return
    }
    try {
      katex.render(trimmed, el, {
        displayMode,
        throwOnError: true,
        strict: false,
        trust: false,
      })
      setError(null)
    } catch (err) {
      el.replaceChildren()
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [hostRef, latex, displayMode])

  return error
}

export function BlockMathNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('editor')
  const latex = typeof node.attrs.latex === 'string' ? node.attrs.latex : ''
  const [editing, setEditing] = useState(() => !latex.trim())
  const [draft, setDraft] = useState(latex)
  const inputRef = useRef<HTMLTextAreaElement | null>(null)
  const mathHostRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    setDraft(latex)
  }, [latex])

  useEffect(() => {
    if (editing) {
      window.requestAnimationFrame(() => inputRef.current?.focus())
    }
  }, [editing])

  const activeLatex = editing ? draft : latex
  const error = useKatexRender(mathHostRef, activeLatex, true)

  const commit = () => {
    if (draft !== latex) {
      updateAttributes({ latex: draft })
    }
    setEditing(false)
    window.requestAnimationFrame(() => editor.commands.focus())
  }

  return (
    <NodeViewWrapper
      className={`my-4 rounded-xl border bg-card/60 transition-colors ${
        selected ? 'border-primary/60 ring-2 ring-primary/15' : 'border-border/70'
      }`}
      data-testid="wysiwyg-block-math-card"
    >
      <div
        contentEditable={false}
        className="flex items-center justify-between gap-2 border-b border-border/60 px-3 py-1.5 text-xs select-none"
      >
        <span className="inline-flex items-center gap-1.5 font-medium text-muted-foreground">
          <Sigma className="size-3.5 text-primary" />
          <span>{t('mathCard.blockTitle')}</span>
        </span>
        <div className="flex items-center gap-1">
          {editing ? (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className="h-6 gap-1 px-2 text-[11px]"
              onClick={commit}
              data-testid="wysiwyg-math-done-btn"
            >
              <Check className="size-3" />
              <span>{t('mathCard.done')}</span>
            </Button>
          ) : (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 px-2 text-[11px] text-muted-foreground hover:text-foreground"
              onClick={() => setEditing(true)}
              data-testid="wysiwyg-math-edit-btn"
            >
              {t('mathCard.editLatex')}
            </Button>
          )}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-6 w-6 text-muted-foreground hover:text-destructive"
            onClick={() => deleteNode()}
            aria-label={t('blockHandle.delete')}
          >
            <Trash2 className="size-3" />
          </Button>
        </div>
      </div>

      {editing && (
        <div contentEditable={false} className="border-b border-border/60 bg-muted/20 p-3">
          <textarea
            ref={inputRef}
            value={draft}
            onChange={(e) => {
              setDraft(e.target.value)
              updateAttributes({ latex: e.target.value })
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Escape' || ((e.ctrlKey || e.metaKey) && e.key === 'Enter')) {
                e.preventDefault()
                e.stopPropagation()
                commit()
              }
            }}
            rows={Math.max(2, Math.min(8, draft.split('\n').length + 1))}
            spellCheck={false}
            placeholder="E = mc^2"
            className="w-full resize-y rounded-lg border border-border bg-background p-2 font-mono text-xs text-foreground focus:outline-none focus:ring-2 focus:ring-primary/30"
            data-testid="wysiwyg-block-math-input"
          />
        </div>
      )}

      <div
        contentEditable={false}
        onClick={() => !editing && setEditing(true)}
        className="min-h-[48px] cursor-pointer overflow-x-auto px-4 py-3 text-center"
      >
        <div ref={mathHostRef} className={activeLatex.trim() && !error ? '' : 'hidden'} />
        {error ? (
          <p className="text-xs text-destructive">{error}</p>
        ) : !activeLatex.trim() ? (
          <p className="text-xs text-muted-foreground">{t('mathCard.emptyPlaceholder')}</p>
        ) : null}
      </div>
    </NodeViewWrapper>
  )
}

export function InlineMathNodeView({
  node,
  updateAttributes,
  editor,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('editor')
  const latex = typeof node.attrs.latex === 'string' ? node.attrs.latex : ''
  const [editing, setEditing] = useState(() => !latex.trim())
  const [draft, setDraft] = useState(latex)
  const [popoverAlign, setPopoverAlign] = useState<{ alignRight: boolean; openAbove: boolean }>({
    alignRight: false,
    openAbove: false,
  })
  const inputRef = useRef<HTMLInputElement | null>(null)
  const mathHostRef = useRef<HTMLSpanElement | null>(null)
  const wrapperRef = useRef<HTMLSpanElement | null>(null)

  useEffect(() => {
    setDraft(latex)
  }, [latex])

  const activeLatex = editing ? draft : latex
  const error = useKatexRender(mathHostRef, activeLatex, false)

  const commit = () => {
    if (draft !== latex) {
      updateAttributes({ latex: draft })
    }
    setEditing(false)
    window.requestAnimationFrame(() => editor.commands.focus())
  }

  useEffect(() => {
    if (!editing) return
    const rect = wrapperRef.current?.getBoundingClientRect()
    if (rect && typeof window !== 'undefined') {
      setPopoverAlign({
        alignRight: window.innerWidth - rect.left < 240,
        openAbove: window.innerHeight - rect.bottom < 80,
      })
    }
    window.requestAnimationFrame(() => inputRef.current?.focus())
    const onPointerDown = (e: MouseEvent) => {
      if (wrapperRef.current && !wrapperRef.current.contains(e.target as Node)) {
        commit()
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    return () => document.removeEventListener('mousedown', onPointerDown)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editing])

  return (
    <NodeViewWrapper as="span" className="relative inline-flex items-baseline align-baseline">
      <span ref={wrapperRef} className="relative inline-flex items-baseline">
        <button
          type="button"
          contentEditable={false}
          onClick={() => setEditing(true)}
          className={`mx-0.5 inline-flex items-center rounded px-1 py-0.5 transition-colors hover:bg-muted/70 ${
            selected ? 'bg-primary/10 ring-1 ring-primary/40' : ''
          }`}
          data-testid="wysiwyg-inline-math-chip"
          title={`$${latex}$`}
        >
          <span ref={mathHostRef} className={activeLatex.trim() && !error ? '' : 'hidden'} />
          {(!activeLatex.trim() || error) && (
            <span className="font-mono text-xs text-muted-foreground">
              {latex || t('mathCard.inlinePlaceholder')}
            </span>
          )}
        </button>

        {editing && (
          <span
            contentEditable={false}
            className={`absolute z-40 flex items-center gap-1.5 rounded-lg border border-border bg-popover p-1.5 shadow-lg ${
              popoverAlign.alignRight ? 'right-0' : 'left-0'
            } ${popoverAlign.openAbove ? 'bottom-full mb-1' : 'top-full mt-1'}`}
            data-testid="wysiwyg-inline-math-popover"
          >
            <input
              ref={inputRef}
              type="text"
              value={draft}
              onChange={(e) => {
                setDraft(e.target.value)
                updateAttributes({ latex: e.target.value })
              }}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter' || e.key === 'Escape') {
                  e.preventDefault()
                  e.stopPropagation()
                  commit()
                }
              }}
              placeholder="x^2 + y^2"
              className="h-7 w-44 rounded border border-border bg-background px-2 font-mono text-xs focus:outline-none focus:ring-1 focus:ring-primary"
              data-testid="wysiwyg-inline-math-input"
            />
            {error && (
              <span className="max-w-[160px] truncate text-[10px] text-destructive" title={error}>
                {error}
              </span>
            )}
          </span>
        )}
      </span>
    </NodeViewWrapper>
  )
}
