import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { Editor } from '@tiptap/react'
import { BubbleMenu } from '@tiptap/react/menus'
import {
  Bold,
  ChevronDown,
  Code,
  Highlighter,
  Italic,
  Link2,
  Sigma,
  Strikethrough,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

interface SelectionBubbleMenuProps {
  editor: Editor
  onOpenLinkPicker: () => void
}

export function SelectionBubbleMenu({ editor, onOpenLinkPicker }: SelectionBubbleMenuProps) {
  const { t } = useTranslation('editor')

  const currentBlockLabel = editor.isActive('heading', { level: 1 })
    ? 'H1'
    : editor.isActive('heading', { level: 2 })
      ? 'H2'
      : editor.isActive('heading', { level: 3 })
        ? 'H3'
        : editor.isActive('bulletList')
          ? t('slash.bulletLabel')
          : editor.isActive('orderedList')
            ? t('slash.numberedLabel')
            : editor.isActive('blockquote')
              ? t('slash.quoteLabel')
              : t('wysiwygSlash.paragraph')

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
      shouldShow={({ editor: ed, state }) => {
        if (state.selection.empty) return false
        if (ed.isActive('codeBlock')) return false
        return true
      }}
      className="flex items-center gap-0.5 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
    >
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            className="inline-flex h-7 items-center gap-1 rounded px-2 text-xs font-medium text-foreground transition-colors hover:bg-muted"
            data-testid="wysiwyg-bubble-block-select"
          >
            <span className="max-w-[72px] truncate">{currentBlockLabel}</span>
            <ChevronDown className="size-3 opacity-70" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-40">
          <DropdownMenuItem onClick={() => editor.chain().focus().setParagraph().run()}>
            {t('wysiwygSlash.paragraph')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => editor.chain().focus().setHeading({ level: 1 }).run()}>
            {t('slash.h1Label')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => editor.chain().focus().setHeading({ level: 2 }).run()}>
            {t('slash.h2Label')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => editor.chain().focus().setHeading({ level: 3 }).run()}>
            {t('slash.h3Label')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => editor.chain().focus().toggleBulletList().run()}>
            {t('slash.bulletLabel')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => editor.chain().focus().toggleOrderedList().run()}>
            {t('slash.numberedLabel')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => editor.chain().focus().toggleBlockquote().run()}>
            {t('slash.quoteLabel')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <span className="mx-0.5 h-4 w-px bg-border" />

      <button
        type="button"
        onClick={() => editor.chain().focus().toggleBold().run()}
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
        onClick={() => editor.chain().focus().toggleItalic().run()}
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
        onClick={() => editor.chain().focus().toggleStrike().run()}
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
        onClick={() => editor.chain().focus().toggleHighlight().run()}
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
        onClick={() => editor.chain().focus().toggleCode().run()}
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
        onClick={handleConvertInlineMath}
        aria-label={t('wysiwygSlash.inlineMath')}
        className="rounded p-1.5 transition-colors hover:bg-muted"
      >
        <Sigma className="size-3.5" />
      </button>

      <span className="mx-0.5 h-4 w-px bg-border" />

      <button
        type="button"
        onClick={onOpenLinkPicker}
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
