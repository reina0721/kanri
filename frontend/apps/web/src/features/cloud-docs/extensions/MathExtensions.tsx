'use client'

import { Node, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'
import katex from 'katex'
import 'katex/dist/katex.min.css'
import { Check, Sigma, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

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

function BlockMathNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const latex = typeof node.attrs.latex === 'string' ? node.attrs.latex : ''
  const editable = editor.isEditable
  const [editing, setEditing] = useState(() => editable && !latex.trim())
  const [draft, setDraft] = useState(latex)
  const inputRef = useRef<HTMLTextAreaElement | null>(null)
  const hostRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    setDraft(latex)
  }, [latex])

  useEffect(() => {
    if (editing) {
      requestAnimationFrame(() => inputRef.current?.focus())
    }
  }, [editing])

  const activeLatex = editing ? draft : latex
  const error = useKatexRender(hostRef, activeLatex, true)

  const commit = () => {
    if (draft !== latex) updateAttributes({ latex: draft })
    setEditing(false)
    requestAnimationFrame(() => editor.commands.focus())
  }

  return (
    <NodeViewWrapper
      className={`my-4 rounded-xl border bg-card/60 transition-colors ${
        selected ? 'border-primary/60 ring-2 ring-primary/15' : 'border-border/70'
      }`}
      data-testid="cloud-doc-block-math"
    >
      <div
        contentEditable={false}
        className="flex items-center justify-between gap-2 border-b border-border/60 px-3 py-1.5 text-xs select-none"
      >
        <span className="inline-flex items-center gap-1.5 font-medium text-muted-foreground">
          <Sigma className="size-3.5 text-primary" />
          <span>{t('cloudDocs.blocks.mathTitle')}</span>
        </span>
        {editable && (
          <div className="flex items-center gap-1">
            {editing ? (
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="h-6 gap-1 px-2 text-[11px]"
                onClick={commit}
              >
                <Check className="size-3" />
                <span>{t('cloudDocs.blocks.mathDone')}</span>
              </Button>
            ) : (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 px-2 text-[11px] text-muted-foreground hover:text-foreground"
                onClick={() => setEditing(true)}
              >
                {t('cloudDocs.blocks.mathEdit')}
              </Button>
            )}
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-6 w-6 text-muted-foreground hover:text-destructive"
              onClick={() => deleteNode()}
              aria-label={t('cloudDocs.blocks.deleteBlock')}
            >
              <Trash2 className="size-3" />
            </Button>
          </div>
        )}
      </div>

      {editing && editable && (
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
          />
        </div>
      )}

      <div
        contentEditable={false}
        onClick={() => editable && !editing && setEditing(true)}
        className={`min-h-[56px] overflow-x-auto px-4 py-3 text-center ${editable ? 'cursor-pointer' : ''}`}
      >
        <div ref={hostRef} />
        {!activeLatex.trim() && (
          <span className="text-xs italic text-muted-foreground">
            {t('cloudDocs.blocks.mathPlaceholder')}
          </span>
        )}
        {error && (
          <div className="mt-2 rounded-md border border-destructive/30 bg-destructive/5 px-2.5 py-1.5 text-left text-xs text-destructive">
            {error}
          </div>
        )}
      </div>
    </NodeViewWrapper>
  )
}

function InlineMathNodeView({ node, updateAttributes, editor }: NodeViewProps) {
  const latex = typeof node.attrs.latex === 'string' ? node.attrs.latex : ''
  const editable = editor.isEditable
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(latex)
  const hostRef = useRef<HTMLSpanElement | null>(null)
  const inputRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => setDraft(latex), [latex])
  useEffect(() => {
    if (editing) requestAnimationFrame(() => inputRef.current?.focus())
  }, [editing])

  const error = useKatexRender(hostRef, editing ? draft : latex, false)

  const commit = () => {
    if (draft !== latex) updateAttributes({ latex: draft })
    setEditing(false)
    requestAnimationFrame(() => editor.commands.focus())
  }

  return (
    <NodeViewWrapper as="span" className="inline-flex items-baseline align-baseline">
      {editing && editable ? (
        <input
          ref={inputRef}
          type="text"
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value)
            updateAttributes({ latex: e.target.value })
          }}
          onBlur={commit}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            if (e.key === 'Enter' || e.key === 'Escape') {
              e.preventDefault()
              e.stopPropagation()
              commit()
            }
          }}
          className="mx-0.5 h-6 w-36 rounded border border-primary/50 bg-background px-1.5 font-mono text-xs focus:outline-none"
        />
      ) : (
        <span
          contentEditable={false}
          onClick={() => editable && setEditing(true)}
          className="mx-0.5 inline-flex items-center rounded px-1 hover:bg-muted/70"
          title={error || latex}
        >
          <span ref={hostRef} />
          {!latex.trim() && <span className="font-mono text-xs text-muted-foreground">$x$</span>}
        </span>
      )}
    </NodeViewWrapper>
  )
}

export const BlockMathExtension = Node.create({
  name: 'blockMath',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 135,

  addAttributes() {
    return { latex: { default: '' } }
  },

  parseHTML() {
    return [{ tag: 'div[data-block-math]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-block-math': 'true' })]
  },

  markdownTokenizer: {
    name: 'blockMath',
    level: 'block',
    start(src: string) {
      return src.indexOf('$$')
    },
    tokenize(src: string) {
      const m = /^\$\$(?:[ \t]*\r?\n)?([\s\S]*?)(?:\r?\n)?\$\$(?:[ \t]*(?:\r?\n|$))/.exec(src)
      if (!m) return undefined
      return { type: 'blockMath', raw: m[0], latex: m[1]!.trim() }
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('blockMath', {
      latex: String((token as { latex?: string }).latex ?? ''),
    })
  },

  renderMarkdown(node) {
    return `$$\n${String(node.attrs?.latex ?? '').trim()}\n$$`
  },

  addNodeView() {
    return ReactNodeViewRenderer(BlockMathNodeView)
  },
})

export const InlineMathExtension = Node.create({
  name: 'inlineMath',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  priority: 130,

  addAttributes() {
    return { latex: { default: '' } }
  },

  parseHTML() {
    return [{ tag: 'span[data-inline-math]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-inline-math': 'true' })]
  },

  markdownTokenizer: {
    name: 'inlineMath',
    level: 'inline',
    start(src: string) {
      return src.indexOf('$')
    },
    tokenize(src: string) {
      if (src.startsWith('$$')) return undefined
      const m = /^\$(?!\s)([^$\r\n]+?)(?<!\s)\$/.exec(src)
      if (!m) return undefined
      const inner = m[1]!
      if (/^\d[\d,.\s]*(?:to|and|-|–|—)\s*$/i.test(inner)) return undefined
      return { type: 'inlineMath', raw: m[0], latex: inner }
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('inlineMath', {
      latex: String((token as { latex?: string }).latex ?? ''),
    })
  },

  renderMarkdown(node) {
    return `$${String(node.attrs?.latex ?? '').trim()}$`
  },

  addNodeView() {
    return ReactNodeViewRenderer(InlineMathNodeView)
  },
})
