'use client'

import type { Editor } from '@tiptap/react'
import { BubbleMenu, type BubbleMenuProps } from '@tiptap/react/menus'
import {
  Bold,
  Check,
  ChevronDown,
  Code,
  Copy,
  GitPullRequestArrow,
  Highlighter,
  Italic,
  Link2,
  Loader2,
  MessageSquarePlus,
  Sparkles,
  Strikethrough,
  X,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { mapApiError } from '@/lib/api'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { runAiAssist, type CloudDocAiAction } from '../api'

const HIGHLIGHT_SWATCHES = [
  { id: 'amber', color: '#fef08a' },
  { id: 'pink', color: '#fbcfe8' },
  { id: 'mint', color: '#bbf7d0' },
  { id: 'sky', color: '#bae6fd' },
  { id: 'violet', color: '#ddd6fe' },
] as const

const shouldShowBubbleMenu: NonNullable<BubbleMenuProps['shouldShow']> = ({
  editor: ed,
  state,
}) => {
  if (!ed.isEditable) return false
  if (state.selection.empty) return false
  if ('node' in state.selection && Boolean((state.selection as { node?: unknown }).node)) {
    return false
  }
  if (ed.isActive('codeBlock')) return false
  return true
}

export interface SelectionBubbleMenuProps {
  editor: Editor
  aiEnabled?: boolean
  compact?: boolean
  onOpenLinkPicker: () => void
  onRequestComment?: (selectedText: string) => void
  onProposeSuggestion?: (selectedText: string) => void
}

export function SelectionBubbleMenu({
  editor,
  aiEnabled = false,
  compact = false,
  onOpenLinkPicker,
  onRequestComment,
  onProposeSuggestion,
}: SelectionBubbleMenuProps) {
  const { t } = useTranslation('kanri')
  const [blockMenuOpen, setBlockMenuOpen] = useState(false)
  const [highlightOpen, setHighlightOpen] = useState(false)
  const [aiOpen, setAiOpen] = useState(false)
  const [aiLoading, setAiLoading] = useState(false)
  const [aiResult, setAiResult] = useState<string | null>(null)
  const [aiCopied, setAiCopied] = useState(false)
  const [, setTick] = useState(0)
  const containerRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const sync = () => {
      setTick((n) => (n + 1) % 100_000)
      if (editor.state.selection.empty) {
        setBlockMenuOpen(false)
        setHighlightOpen(false)
        if (!aiLoading && !aiResult) setAiOpen(false)
      }
    }
    const onTx = ({
      transaction,
    }: {
      transaction: { docChanged: boolean; selectionSet: boolean; storedMarksSet: boolean }
    }) => {
      if (transaction.docChanged || transaction.selectionSet || transaction.storedMarksSet) {
        sync()
      }
    }
    editor.on('selectionUpdate', sync)
    editor.on('transaction', onTx)
    return () => {
      editor.off('selectionUpdate', sync)
      editor.off('transaction', onTx)
    }
  }, [editor, aiLoading, aiResult])

  useEffect(() => {
    if (!blockMenuOpen && !highlightOpen && !aiOpen) return
    const onMouseDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setBlockMenuOpen(false)
        setHighlightOpen(false)
        setAiOpen(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        setBlockMenuOpen(false)
        setHighlightOpen(false)
        setAiOpen(false)
      }
    }
    document.addEventListener('mousedown', onMouseDown)
    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      document.removeEventListener('mousedown', onMouseDown)
      document.removeEventListener('keydown', onKeyDown, true)
    }
  }, [blockMenuOpen, highlightOpen, aiOpen])

  const getSelectedText = () => {
    const { from, to } = editor.state.selection
    return editor.state.doc.textBetween(from, to, '\n').trim()
  }

  const handleRunAi = async (action: CloudDocAiAction) => {
    const selected = getSelectedText()
    if (!selected) {
      toast.info(t('cloudDocs.ai.emptySelection'))
      return
    }
    setAiLoading(true)
    setAiResult(null)
    try {
      const res = await runAiAssist(action, selected)
      setAiResult(res.result?.trim() || '')
    } catch (err) {
      toast.error(mapApiError(err, t('cloudDocs.ai.error')).message)
    } finally {
      setAiLoading(false)
    }
  }

  const applyAiReplace = () => {
    if (!aiResult) return
    const { from, to } = editor.state.selection
    editor.chain().focus().deleteRange({ from, to }).insertContent(aiResult).run()
    setAiResult(null)
    setAiOpen(false)
  }

  const applyAiInsertBelow = () => {
    if (!aiResult) return
    const { to } = editor.state.selection
    editor.chain().focus().insertContentAt(to, `\n\n${aiResult}`).run()
    setAiResult(null)
    setAiOpen(false)
  }

  const currentBlockLabel = editor.isActive('heading', { level: 1 })
    ? 'H1'
    : editor.isActive('heading', { level: 2 })
      ? 'H2'
      : editor.isActive('heading', { level: 3 })
        ? 'H3'
        : editor.isActive('bulletList')
          ? t('cloudDocs.bubble.bulletList')
          : editor.isActive('orderedList')
            ? t('cloudDocs.bubble.orderedList')
            : editor.isActive('taskList')
              ? t('cloudDocs.bubble.taskList')
              : editor.isActive('blockquote')
                ? t('cloudDocs.bubble.blockquote')
                : editor.isActive('callout')
                  ? t('cloudDocs.bubble.callout')
                  : t('cloudDocs.bubble.paragraph')

  const turnIntoOptions: Array<{ id: string; label: string; active: boolean; run: () => void }> = [
    {
      id: 'p',
      label: t('cloudDocs.bubble.paragraph'),
      active: editor.isActive('paragraph') && !editor.isActive('callout'),
      run: () => editor.chain().focus().setParagraph().run(),
    },
    {
      id: 'h1',
      label: t('cloudDocs.bubble.h1'),
      active: editor.isActive('heading', { level: 1 }),
      run: () => editor.chain().focus().setHeading({ level: 1 }).run(),
    },
    {
      id: 'h2',
      label: t('cloudDocs.bubble.h2'),
      active: editor.isActive('heading', { level: 2 }),
      run: () => editor.chain().focus().setHeading({ level: 2 }).run(),
    },
    {
      id: 'h3',
      label: t('cloudDocs.bubble.h3'),
      active: editor.isActive('heading', { level: 3 }),
      run: () => editor.chain().focus().setHeading({ level: 3 }).run(),
    },
    {
      id: 'bullet',
      label: t('cloudDocs.bubble.bulletList'),
      active: editor.isActive('bulletList'),
      run: () => editor.chain().focus().toggleBulletList().run(),
    },
    {
      id: 'ordered',
      label: t('cloudDocs.bubble.orderedList'),
      active: editor.isActive('orderedList'),
      run: () => editor.chain().focus().toggleOrderedList().run(),
    },
    {
      id: 'task',
      label: t('cloudDocs.bubble.taskList'),
      active: editor.isActive('taskList'),
      run: () => editor.chain().focus().toggleTaskList().run(),
    },
    {
      id: 'quote',
      label: t('cloudDocs.bubble.blockquote'),
      active: editor.isActive('blockquote'),
      run: () => editor.chain().focus().toggleBlockquote().run(),
    },
    {
      id: 'code',
      label: t('cloudDocs.bubble.codeBlock'),
      active: editor.isActive('codeBlock'),
      run: () => editor.chain().focus().toggleCodeBlock().run(),
    },
    {
      id: 'callout',
      label: t('cloudDocs.bubble.callout'),
      active: editor.isActive('callout'),
      run: () => {
        if (editor.isActive('callout')) return
        const { $from } = editor.state.selection
        // Find the nearest enclosing textblock so we wrap the entire block cleanly
        // instead of splitting a sentence mid-line.
        let targetDepth = $from.depth
        while (targetDepth > 0 && !$from.node(targetDepth).isTextblock) {
          targetDepth -= 1
        }
        if (targetDepth > 0) {
          const blockPos = $from.before(targetDepth)
          const blockNode = $from.node(targetDepth)
          const inlineContent = blockNode.content.toJSON() as
            | Array<Record<string, unknown>>
            | undefined
          editor
            .chain()
            .focus()
            .deleteRange({ from: blockPos, to: blockPos + blockNode.nodeSize })
            .insertContentAt(blockPos, {
              type: 'callout',
              attrs: { kind: 'note', title: '' },
              content: [
                {
                  type: 'paragraph',
                  content: Array.isArray(inlineContent) ? inlineContent : [],
                },
              ],
            })
            .run()
          return
        }
        const text = getSelectedText()
        editor
          .chain()
          .focus()
          .insertContent({
            type: 'callout',
            attrs: { kind: 'note', title: '' },
            content: [{ type: 'paragraph', content: text ? [{ type: 'text', text }] : [] }],
          })
          .run()
      },
    },
  ]

  const aiActions: Array<{ id: CloudDocAiAction; label: string }> = [
    { id: 'polish', label: t('cloudDocs.ai.polish') },
    { id: 'summarize', label: t('cloudDocs.ai.summarize') },
    { id: 'translate', label: t('cloudDocs.ai.translate') },
    { id: 'expand', label: t('cloudDocs.ai.expand') },
    { id: 'action_items', label: t('cloudDocs.ai.actionItems') },
  ]

  return (
    <BubbleMenu editor={editor} shouldShow={shouldShowBubbleMenu}>
      <div
        ref={containerRef}
        className="relative flex flex-wrap items-center gap-0.5 rounded-xl border border-zinc-200/90 bg-white p-1 text-zinc-900 shadow-xl ring-1 ring-black/[0.04] dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-100 dark:ring-white/[0.06]"
        data-testid="cloud-doc-bubble-menu"
      >
        {/* Turn into */}
        <div className="relative">
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setHighlightOpen(false)
              setAiOpen(false)
              setBlockMenuOpen((o) => !o)
            }}
            className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs font-medium text-foreground transition-colors hover:bg-muted"
            aria-label={t('cloudDocs.bubble.turnInto')}
          >
            <span className="max-w-[78px] truncate">{currentBlockLabel}</span>
            <ChevronDown className="size-3 opacity-70" />
          </button>

          {blockMenuOpen && (
            <div className="absolute left-0 top-full z-50 mt-1.5 w-44 rounded-xl border border-zinc-200/90 bg-white p-1 text-zinc-900 shadow-xl ring-1 ring-black/[0.04] dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-100 dark:ring-white/[0.06]">
              {turnIntoOptions.map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    opt.run()
                    setBlockMenuOpen(false)
                  }}
                  className={cn(
                    'flex w-full items-center justify-between rounded-md px-2.5 py-1.5 text-left text-xs transition-colors hover:bg-muted',
                    opt.active && 'bg-primary/10 font-medium text-primary',
                  )}
                >
                  <span>{opt.label}</span>
                  {opt.active && <Check className="size-3" />}
                </button>
              ))}
            </div>
          )}
        </div>

        <span className="mx-0.5 h-4 w-px bg-border" />

        {/* Inline marks */}
        <BubbleIconBtn
          active={editor.isActive('bold')}
          label={t('cloudDocs.bubble.bold')}
          onClick={() => editor.chain().focus().toggleBold().run()}
        >
          <Bold className="size-3.5" />
        </BubbleIconBtn>

        <BubbleIconBtn
          active={editor.isActive('italic')}
          label={t('cloudDocs.bubble.italic')}
          onClick={() => editor.chain().focus().toggleItalic().run()}
        >
          <Italic className="size-3.5" />
        </BubbleIconBtn>

        <BubbleIconBtn
          active={editor.isActive('strike')}
          label={t('cloudDocs.bubble.strike')}
          onClick={() => editor.chain().focus().toggleStrike().run()}
        >
          <Strikethrough className="size-3.5" />
        </BubbleIconBtn>

        <BubbleIconBtn
          active={editor.isActive('code')}
          label={t('cloudDocs.bubble.code')}
          onClick={() => editor.chain().focus().toggleCode().run()}
        >
          <Code className="size-3.5" />
        </BubbleIconBtn>

        {/* Highlight colors */}
        <div className="relative">
          <BubbleIconBtn
            active={editor.isActive('highlight')}
            label={t('cloudDocs.bubble.highlight')}
            onClick={() => {
              setBlockMenuOpen(false)
              setAiOpen(false)
              setHighlightOpen((o) => !o)
            }}
          >
            <Highlighter className="size-3.5" />
          </BubbleIconBtn>
          {highlightOpen && (
            <div className="absolute left-1/2 top-full z-50 mt-1.5 flex -translate-x-1/2 items-center gap-1.5 rounded-xl border border-zinc-200/90 bg-white p-1.5 shadow-xl ring-1 ring-black/[0.04] dark:border-zinc-800 dark:bg-zinc-900 dark:ring-white/[0.06]">
              {HIGHLIGHT_SWATCHES.map((sw) => (
                <button
                  key={sw.id}
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    editor.chain().focus().toggleHighlight({ color: sw.color }).run()
                    setHighlightOpen(false)
                  }}
                  style={{ backgroundColor: sw.color }}
                  className="size-5 rounded-full border border-black/15 transition-transform hover:scale-110"
                  aria-label={sw.id}
                />
              ))}
              <button
                type="button"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  editor.chain().focus().unsetHighlight().run()
                  setHighlightOpen(false)
                }}
                className="flex size-5 items-center justify-center rounded-full border border-border text-muted-foreground hover:bg-muted"
                title={t('cloudDocs.bubble.clearHighlight')}
              >
                <X className="size-3" />
              </button>
            </div>
          )}
        </div>

        {/* Link / [[Page]] */}
        <BubbleIconBtn
          active={editor.isActive('link')}
          label={t('cloudDocs.bubble.link')}
          onClick={onOpenLinkPicker}
        >
          <Link2 className="size-3.5" />
        </BubbleIconBtn>

        {!compact && (
          <>
            <span className="mx-0.5 h-4 w-px bg-border" />

            {onRequestComment && (
              <BubbleIconBtn
                active={false}
                label={t('cloudDocs.bubble.comment')}
                onClick={() => {
                  const text = getSelectedText()
                  if (text) onRequestComment(text)
                }}
              >
                <MessageSquarePlus className="size-3.5" />
              </BubbleIconBtn>
            )}

            {onProposeSuggestion && (
              <BubbleIconBtn
                active={false}
                label={t('cloudDocs.bubble.suggestEdit')}
                onClick={() => {
                  const text = getSelectedText()
                  if (text) onProposeSuggestion(text)
                }}
              >
                <GitPullRequestArrow className="size-3.5" />
              </BubbleIconBtn>
            )}

            {aiEnabled && (
              <div className="relative">
                <button
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    setBlockMenuOpen(false)
                    setHighlightOpen(false)
                    setAiOpen((o) => !o)
                  }}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs font-medium transition-colors',
                    aiOpen
                      ? 'bg-primary/15 text-primary'
                      : 'text-primary hover:bg-primary/10',
                  )}
                >
                  <Sparkles className="size-3.5" />
                  <span>{t('cloudDocs.bubble.aiAssist')}</span>
                </button>

                {aiOpen && (
                  <div className="absolute right-0 top-full z-50 mt-1.5 w-72 rounded-xl border border-zinc-200/90 bg-white p-2 text-zinc-900 shadow-xl ring-1 ring-black/[0.04] dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-100 dark:ring-white/[0.06]">
                    <div className="mb-1.5 flex items-center justify-between px-1">
                      <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-primary">
                        <Sparkles className="size-3" />
                        {t('cloudDocs.ai.title')}
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          setAiOpen(false)
                          setAiResult(null)
                        }}
                        className="rounded p-0.5 text-muted-foreground hover:bg-muted"
                      >
                        <X className="size-3.5" />
                      </button>
                    </div>

                    {aiLoading ? (
                      <div className="flex items-center gap-2 rounded-lg bg-muted/40 px-3 py-4 text-xs text-muted-foreground">
                        <Loader2 className="size-4 animate-spin text-primary" />
                        <span>{t('cloudDocs.ai.running')}</span>
                      </div>
                    ) : aiResult !== null ? (
                      <div className="space-y-2">
                        <div className="max-h-48 overflow-y-auto whitespace-pre-wrap rounded-lg border bg-muted/30 p-2.5 text-xs leading-relaxed text-foreground">
                          {aiResult}
                        </div>
                        <div className="flex flex-wrap items-center justify-end gap-1.5">
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 px-2 text-xs"
                            onClick={() => {
                              copyTextToClipboard(aiResult)
                              setAiCopied(true)
                              window.setTimeout(() => setAiCopied(false), 1400)
                            }}
                          >
                            {aiCopied ? (
                              <Check className="mr-1 size-3 text-emerald-600" />
                            ) : (
                              <Copy className="mr-1 size-3" />
                            )}
                            {aiCopied ? t('cloudDocs.ai.copied') : t('cloudDocs.ai.copy')}
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 px-2 text-xs"
                            onClick={applyAiInsertBelow}
                          >
                            {t('cloudDocs.ai.insertBelow')}
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            className="h-7 px-2.5 text-xs"
                            onClick={applyAiReplace}
                          >
                            {t('cloudDocs.ai.replace')}
                          </Button>
                        </div>
                      </div>
                    ) : (
                      <div className="space-y-0.5">
                        {aiActions.map((act) => (
                          <button
                            key={act.id}
                            type="button"
                            onMouseDown={(e) => e.preventDefault()}
                            onClick={() => void handleRunAi(act.id)}
                            className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs text-foreground transition-colors hover:bg-muted"
                          >
                            <Sparkles className="size-3 text-primary/70" />
                            <span>{act.label}</span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}
          </>
        )}
      </div>
    </BubbleMenu>
  )
}

function BubbleIconBtn({
  active,
  label,
  onClick,
  children,
}: {
  active: boolean
  label: string
  onClick: () => void
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
      aria-label={label}
      title={label}
      aria-pressed={active}
      className={cn(
        'flex size-7 items-center justify-center rounded-md transition-colors',
        active
          ? 'bg-primary/15 text-primary'
          : 'text-foreground/85 hover:bg-muted hover:text-foreground',
      )}
    >
      {children}
    </button>
  )
}
