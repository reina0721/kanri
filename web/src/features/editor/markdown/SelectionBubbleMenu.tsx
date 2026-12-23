import type { Editor } from '@tiptap/react'
import { BubbleMenu, type BubbleMenuProps } from '@tiptap/react/menus'
import {
  Bold,
  Check,
  ChevronDown,
  Code,
  Highlighter,
  Italic,
  Link2,
  Sigma,
  Strikethrough,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface SelectionBubbleMenuProps {
  editor: Editor
  onOpenLinkPicker: () => void
}

// Stable module-level predicate so <BubbleMenu> never unregisters/re-registers its plugin on re-renders
const shouldShowSelectionBubbleMenu: NonNullable<BubbleMenuProps['shouldShow']> = ({
  editor: ed,
  state,
}) => {
  if (state.selection.empty) return false
  // Do not display text bubble menu when an atomic block/image NodeSelection is active
  if ('node' in state.selection && Boolean((state.selection as { node?: unknown }).node)) {
    return false
  }
  if (ed.isActive('codeBlock')) return false
  return true
}

export function SelectionBubbleMenu({ editor, onOpenLinkPicker }: SelectionBubbleMenuProps) {
  const { t } = useTranslation('editor')
  const [blockMenuOpen, setBlockMenuOpen] = useState(false)
  const [, setSelectionTick] = useState(0)
  const menuContainerRef = useRef<HTMLDivElement | null>(null)

  // Keep active formatting buttons in sync with meaningful editor changes only
  // (ignoring meta/plugin transactions so BubbleMenu can never trigger a feedback loop)
  useEffect(() => {
    const sync = () => {
      setSelectionTick((n) => (n + 1) % 100_000)
      if (editor.state.selection.empty) {
        setBlockMenuOpen(false)
      }
    }
    const onTransaction = ({
      transaction,
    }: {
      transaction: { docChanged: boolean; selectionSet: boolean; storedMarksSet: boolean }
    }) => {
      if (transaction.docChanged || transaction.selectionSet || transaction.storedMarksSet) {
        sync()
      }
    }
    editor.on('selectionUpdate', sync)
    editor.on('transaction', onTransaction)
    return () => {
      editor.off('selectionUpdate', sync)
      editor.off('transaction', onTransaction)
    }
  }, [editor])

  // Close inline block submenu on outside click or Escape (never uses a Portal, so it can never fly to (0,0))
  useEffect(() => {
    if (!blockMenuOpen) return
    const onPointerDown = (e: MouseEvent) => {
      if (menuContainerRef.current && !menuContainerRef.current.contains(e.target as Node)) {
        setBlockMenuOpen(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        setBlockMenuOpen(false)
        editor.commands.focus()
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown, true)
    }
  }, [blockMenuOpen, editor])

  const currentBlockId = editor.isActive('heading', { level: 1 })
    ? 'h1'
    : editor.isActive('heading', { level: 2 })
      ? 'h2'
      : editor.isActive('heading', { level: 3 })
        ? 'h3'
        : editor.isActive('bulletList')
          ? 'bullet'
          : editor.isActive('orderedList')
            ? 'ordered'
            : editor.isActive('blockquote')
              ? 'quote'
              : 'paragraph'

  const currentBlockLabel =
    currentBlockId === 'h1'
      ? 'H1'
      : currentBlockId === 'h2'
        ? 'H2'
        : currentBlockId === 'h3'
          ? 'H3'
          : currentBlockId === 'bullet'
            ? t('slash.bulletLabel')
            : currentBlockId === 'ordered'
              ? t('slash.numberedLabel')
              : currentBlockId === 'quote'
                ? t('slash.quoteLabel')
                : t('wysiwygSlash.paragraph')

  const blockOptions: Array<{ id: string; label: string; run: () => void }> = [
    {
      id: 'paragraph',
      label: t('wysiwygSlash.paragraph'),
      run: () => editor.chain().focus().setParagraph().run(),
    },
    {
      id: 'h1',
      label: t('slash.h1Label'),
      run: () => editor.chain().focus().setHeading({ level: 1 }).run(),
    },
    {
      id: 'h2',
      label: t('slash.h2Label'),
      run: () => editor.chain().focus().setHeading({ level: 2 }).run(),
    },
    {
      id: 'h3',
      label: t('slash.h3Label'),
      run: () => editor.chain().focus().setHeading({ level: 3 }).run(),
    },
    {
      id: 'bullet',
      label: t('slash.bulletLabel'),
      run: () => editor.chain().focus().toggleBulletList().run(),
    },
    {
      id: 'ordered',
      label: t('slash.numberedLabel'),
      run: () => editor.chain().focus().toggleOrderedList().run(),
    },
    {
      id: 'quote',
      label: t('slash.quoteLabel'),
      run: () => editor.chain().focus().toggleBlockquote().run(),
    },
  ]

  const handleConvertInlineMath = () => {
    const { from, to } = editor.state.selection
    const selectedText = editor.state.doc.textBetween(from, to, ' ')
    editor
      .chain()
      .focus()
      .deleteRange({ from, to })
      .insertContent({
        type: 'inlineMath',
        attrs: { latex: selectedText.trim() },
      })
      .run()
  }

  return (
    <BubbleMenu
      editor={editor}
      shouldShow={shouldShowSelectionBubbleMenu}
      className="relative z-40 flex items-center gap-0.5 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
    >
      {/* Inline anchored block-type menu (no Portal) so it never teleports to (0,0) on blur */}
      <div ref={menuContainerRef} className="relative">
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => setBlockMenuOpen((v) => !v)}
          aria-expanded={blockMenuOpen}
          aria-haspopup="menu"
          className="inline-flex h-7 items-center gap-1 rounded px-2 text-xs font-medium text-foreground transition-colors hover:bg-muted"
          data-testid="wysiwyg-bubble-block-select"
        >
          <span className="max-w-[72px] truncate">{currentBlockLabel}</span>
          <ChevronDown className="size-3 opacity-70" />
        </button>

        {blockMenuOpen && (
          <div
            role="menu"
            className="absolute left-0 top-full z-50 mt-1.5 w-40 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
            data-testid="wysiwyg-bubble-block-menu"
          >
            {blockOptions.map((opt) => (
              <button
                key={opt.id}
                type="button"
                role="menuitem"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  opt.run()
                  setBlockMenuOpen(false)
                }}
                className={`flex w-full items-center justify-between rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:bg-muted ${
                  currentBlockId === opt.id ? 'bg-primary/10 font-medium text-primary' : ''
                }`}
              >
                <span className="truncate">{opt.label}</span>
                {currentBlockId === opt.id && <Check className="size-3 shrink-0" />}
              </button>
            ))}
          </div>
        )}
      </div>

      <span className="mx-0.5 h-4 w-px bg-border" />

      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => editor.chain().focus().toggleBold().run()}
        title={t('toolbar.bold')}
        aria-label={t('toolbar.bold')}
        aria-pressed={editor.isActive('bold')}
        className={`rounded p-1.5 transition-colors hover:bg-muted ${
          editor.isActive('bold') ? 'bg-primary/15 text-primary' : ''
        }`}
      >
        <Bold className="size-3.5" />
      </button>
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => editor.chain().focus().toggleItalic().run()}
        title={t('toolbar.italic')}
        aria-label={t('toolbar.italic')}
        aria-pressed={editor.isActive('italic')}
        className={`rounded p-1.5 transition-colors hover:bg-muted ${
          editor.isActive('italic') ? 'bg-primary/15 text-primary' : ''
        }`}
      >
        <Italic className="size-3.5" />
      </button>
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => editor.chain().focus().toggleStrike().run()}
        title={t('toolbar.strikethrough')}
        aria-label={t('toolbar.strikethrough')}
        aria-pressed={editor.isActive('strike')}
        className={`rounded p-1.5 transition-colors hover:bg-muted ${
          editor.isActive('strike') ? 'bg-primary/15 text-primary' : ''
        }`}
      >
        <Strikethrough className="size-3.5" />
      </button>
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => editor.chain().focus().toggleHighlight().run()}
        title={t('wysiwyg.highlight')}
        aria-label={t('wysiwyg.highlight')}
        aria-pressed={editor.isActive('highlight')}
        className={`rounded p-1.5 transition-colors hover:bg-muted ${
          editor.isActive('highlight') ? 'bg-primary/15 text-primary' : ''
        }`}
      >
        <Highlighter className="size-3.5" />
      </button>
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => editor.chain().focus().toggleCode().run()}
        title={t('toolbar.inlineCode')}
        aria-label={t('toolbar.inlineCode')}
        aria-pressed={editor.isActive('code')}
        className={`rounded p-1.5 transition-colors hover:bg-muted ${
          editor.isActive('code') ? 'bg-primary/15 text-primary' : ''
        }`}
      >
        <Code className="size-3.5" />
      </button>
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={handleConvertInlineMath}
        title={t('wysiwygSlash.inlineMath')}
        aria-label={t('wysiwygSlash.inlineMath')}
        className="rounded p-1.5 transition-colors hover:bg-muted"
      >
        <Sigma className="size-3.5" />
      </button>

      <span className="mx-0.5 h-4 w-px bg-border" />

      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => {
          setBlockMenuOpen(false)
          onOpenLinkPicker()
        }}
        title={t('toolbar.link')}
        aria-label={t('toolbar.link')}
        aria-pressed={editor.isActive('link')}
        className={`rounded p-1.5 transition-colors hover:bg-muted ${
          editor.isActive('link') ? 'bg-primary/15 text-primary' : ''
        }`}
        data-testid="wysiwyg-bubble-link-btn"
      >
        <Link2 className="size-3.5" />
      </button>
    </BubbleMenu>
  )
}
