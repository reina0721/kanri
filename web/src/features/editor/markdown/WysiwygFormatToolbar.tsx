import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import type { Editor } from '@tiptap/react'
import {
  AlertOctagon,
  AlertTriangle,
  Bold,
  Check,
  ChevronDown,
  Code,
  Code2,
  GitBranch,
  Highlighter,
  Info,
  Italic,
  Lightbulb,
  Link2,
  List,
  ListChecks,
  ListOrdered,
  MessageSquareWarning,
  Minus,
  Paperclip,
  Plus,
  Quote,
  Redo2,
  RemoveFormatting,
  Search,
  Sigma,
  Strikethrough,
  Table as TableIcon,
  Undo2,
  Workflow,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

export interface WysiwygFormatToolbarProps {
  editor: Editor | null
  canUpload: boolean
  onTriggerUpload: () => void
  onOpenLinkPicker: () => void
  findOpen: boolean
  onToggleFind: () => void
}

const CALLOUT_CHOICES = [
  { kind: 'note', icon: Info, labelKey: 'callout.note', colorClass: 'text-sky-600 dark:text-sky-400' },
  { kind: 'tip', icon: Lightbulb, labelKey: 'callout.tip', colorClass: 'text-emerald-600 dark:text-emerald-400' },
  { kind: 'important', icon: MessageSquareWarning, labelKey: 'callout.important', colorClass: 'text-violet-600 dark:text-violet-400' },
  { kind: 'warning', icon: AlertTriangle, labelKey: 'callout.warning', colorClass: 'text-amber-600 dark:text-amber-400' },
  { kind: 'caution', icon: AlertOctagon, labelKey: 'callout.caution', colorClass: 'text-rose-600 dark:text-rose-400' },
] as const

const MERMAID_CHOICES = [
  {
    id: 'flowchart',
    labelKey: 'mermaidCard.tplFlowchart',
    code: 'flowchart TD\n  A[Start] --> B{Decision}\n  B -->|Yes| C[Done]\n  B -->|No| D[Retry]',
  },
  {
    id: 'sequence',
    labelKey: 'mermaidCard.tplSequence',
    code: 'sequenceDiagram\n  participant User\n  participant System\n  User->>System: Request\n  System-->>User: Response',
  },
  {
    id: 'state',
    labelKey: 'mermaidCard.tplState',
    code: 'stateDiagram-v2\n  [*] --> Draft\n  Draft --> Review\n  Review --> Published\n  Published --> [*]',
  },
  {
    id: 'er',
    labelKey: 'mermaidCard.tplEr',
    code: 'erDiagram\n  WORKSPACE ||--o{ DOCUMENT : contains\n  DOCUMENT ||--o{ VERSION : tracks',
  },
] as const

function ToolbarIconBtn({
  active = false,
  disabled = false,
  title,
  ariaLabel,
  onClick,
  testId,
  className,
  children,
}: {
  active?: boolean
  disabled?: boolean
  title: string
  ariaLabel?: string
  onClick: () => void
  testId?: string
  className?: string
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      disabled={disabled}
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
      title={title}
      aria-label={ariaLabel || title}
      aria-pressed={active}
      data-testid={testId}
      className={cn(
        'inline-flex h-7 min-w-7 items-center justify-center gap-1 rounded-md px-1.5 text-xs transition-colors',
        active
          ? 'bg-primary/15 font-medium text-primary'
          : 'text-foreground/80 hover:bg-muted hover:text-foreground',
        disabled && 'cursor-not-allowed opacity-35 hover:bg-transparent',
        className,
      )}
    >
      {children}
    </button>
  )
}

export function WysiwygFormatToolbar({
  editor,
  canUpload,
  onTriggerUpload,
  onOpenLinkPicker,
  findOpen,
  onToggleFind,
}: WysiwygFormatToolbarProps) {
  const { t } = useTranslation('editor')
  const subheaderRoot = useLayoutPortalsStore((s) => s.subheaderRoot)
  const [, setTick] = useState(0)

  useEffect(() => {
    if (!editor) return
    const sync = () => setTick((n) => (n + 1) % 100_000)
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

  if (!editor) return null

  const activeHeadingLevel: 0 | 1 | 2 | 3 | 4 = editor.isActive('heading', { level: 1 })
    ? 1
    : editor.isActive('heading', { level: 2 })
      ? 2
      : editor.isActive('heading', { level: 3 })
        ? 3
        : editor.isActive('heading', { level: 4 })
          ? 4
          : 0

  const activeStyleLabel =
    activeHeadingLevel === 1
      ? t('wysiwygToolbar.h1Short')
      : activeHeadingLevel === 2
        ? t('wysiwygToolbar.h2Short')
        : activeHeadingLevel === 3
          ? t('wysiwygToolbar.h3Short')
          : activeHeadingLevel === 4
            ? t('wysiwygToolbar.h4Short')
            : t('wysiwygSlash.paragraph')

  const insertTable = () => {
    editor.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()
  }

  const insertCallout = (kind: string = 'note') => {
    editor
      .chain()
      .focus()
      .insertContent({
        type: 'callout',
        attrs: { kind, title: '' },
        content: [{ type: 'paragraph' }],
      })
      .run()
  }

  const insertMermaid = (code: string = MERMAID_CHOICES[0].code) => {
    editor
      .chain()
      .focus()
      .insertContent({
        type: 'mermaidBlock',
        attrs: { code },
      })
      .run()
  }

  const insertBlockMath = () => {
    editor
      .chain()
      .focus()
      .insertContent({
        type: 'blockMath',
        attrs: { latex: 'E = mc^2' },
      })
      .run()
  }

  const insertInlineMath = () => {
    editor
      .chain()
      .focus()
      .insertContent({
        type: 'inlineMath',
        attrs: { latex: '' },
      })
      .run()
  }

  const canUndo = editor.can().undo()
  const canRedo = editor.can().redo()

  const toolbarContent = (
    <div
      role="toolbar"
      aria-label={t('wysiwygToolbar.ariaLabel')}
      data-testid="wysiwyg-format-toolbar"
      className="flex min-h-10 w-full items-center justify-between gap-1.5 border-b border-border/60 bg-muted/25 px-3 py-1 backdrop-blur-xs sm:px-4"
    >
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-0.5">
        {/* 1. Prominent "+ Insert" Menu (Yuque / Feishu / WPS signature entry) */}
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              className="mr-1 inline-flex h-7 items-center gap-1 rounded-md bg-primary/12 px-2.5 text-xs font-semibold text-primary transition-colors hover:bg-primary/20"
              data-testid="wysiwyg-toolbar-insert-btn"
            >
              <Plus className="size-3.5 shrink-0" />
              <span>{t('wysiwygToolbar.insert')}</span>
              <ChevronDown className="size-3 opacity-75" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-60">
            <DropdownMenuLabel className="text-[11px] font-semibold text-muted-foreground">
              {t('wysiwygToolbar.groupCommon')}
            </DropdownMenuLabel>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={insertTable}
              data-testid="wysiwyg-insert-table"
            >
              <span className="inline-flex items-center gap-2">
                <TableIcon className="size-3.5 text-muted-foreground" />
                <span>{t('toolbar.tableTooltip')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/table</span>
            </DropdownMenuItem>
            {canUpload && (
              <DropdownMenuItem
                className="cursor-pointer justify-between gap-2 text-xs"
                onClick={onTriggerUpload}
                data-testid="wysiwyg-insert-upload"
              >
                <span className="inline-flex items-center gap-2">
                  <Paperclip className="size-3.5 text-muted-foreground" />
                  <span>{t('wysiwygSlash.uploadMedia')}</span>
                </span>
                <span className="font-mono text-[10px] text-muted-foreground">/upload</span>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={onOpenLinkPicker}
              data-testid="wysiwyg-insert-link"
            >
              <span className="inline-flex items-center gap-2">
                <Link2 className="size-3.5 text-muted-foreground" />
                <span>{t('wysiwygSlash.linkDocument')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">Ctrl+K</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={() => editor.chain().focus().setHorizontalRule().run()}
            >
              <span className="inline-flex items-center gap-2">
                <Minus className="size-3.5 text-muted-foreground" />
                <span>{t('toolbar.horizontalRuleTooltip')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/hr</span>
            </DropdownMenuItem>

            <DropdownMenuSeparator />
            <DropdownMenuLabel className="text-[11px] font-semibold text-muted-foreground">
              {t('wysiwygToolbar.groupRich')}
            </DropdownMenuLabel>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={() => insertCallout('note')}
              data-testid="wysiwyg-insert-callout"
            >
              <span className="inline-flex items-center gap-2">
                <MessageSquareWarning className="size-3.5 text-muted-foreground" />
                <span>{t('wysiwygSlash.callout')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/callout</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={() => editor.chain().focus().toggleCodeBlock().run()}
              data-testid="wysiwyg-insert-codeblock"
            >
              <span className="inline-flex items-center gap-2">
                <Code2 className="size-3.5 text-muted-foreground" />
                <span>{t('toolbar.codeBlockTooltip')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/code</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={() => insertMermaid()}
              data-testid="wysiwyg-insert-mermaid"
            >
              <span className="inline-flex items-center gap-2">
                <Workflow className="size-3.5 text-muted-foreground" />
                <span>{t('mermaidCard.title')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/mermaid</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={insertBlockMath}
              data-testid="wysiwyg-insert-math"
            >
              <span className="inline-flex items-center gap-2">
                <Sigma className="size-3.5 text-muted-foreground" />
                <span>{t('mathCard.blockTitle')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/math</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between gap-2 text-xs"
              onClick={insertInlineMath}
            >
              <span className="inline-flex items-center gap-2">
                <Sigma className="size-3.5 text-muted-foreground" />
                <span>{t('wysiwygSlash.inlineMath')}</span>
              </span>
              <span className="font-mono text-[10px] text-muted-foreground">/inline</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <span className="mx-1 h-4 w-px bg-border/80" aria-hidden="true" />

        {/* 2. Undo / Redo */}
        <ToolbarIconBtn
          disabled={!canUndo}
          title={`${t('toolbar.undo')} (Ctrl+Z)`}
          onClick={() => editor.chain().focus().undo().run()}
          testId="wysiwyg-btn-undo"
        >
          <Undo2 className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          disabled={!canRedo}
          title={`${t('toolbar.redo')} (Ctrl+Y)`}
          onClick={() => editor.chain().focus().redo().run()}
          testId="wysiwyg-btn-redo"
        >
          <Redo2 className="size-3.5" />
        </ToolbarIconBtn>

        <span className="mx-1 h-4 w-px bg-border/80" aria-hidden="true" />

        {/* 3. WPS-style Heading Quick Strip (wide screens) + Compact Dropdown (medium/narrow screens) */}
        <div
          className="hidden items-center gap-0.5 rounded-md border border-border/60 bg-background/70 p-0.5 xl:inline-flex"
          data-testid="wysiwyg-style-strip"
        >
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => editor.chain().focus().setParagraph().run()}
            aria-pressed={activeHeadingLevel === 0}
            className={cn(
              'h-6 rounded px-2 text-xs transition-colors',
              activeHeadingLevel === 0
                ? 'bg-primary/15 font-semibold text-primary'
                : 'text-muted-foreground hover:bg-muted hover:text-foreground',
            )}
            data-testid="wysiwyg-style-paragraph"
          >
            {t('wysiwygSlash.paragraph')}
          </button>
          {([1, 2, 3] as const).map((lvl) => (
            <button
              key={lvl}
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => editor.chain().focus().toggleHeading({ level: lvl }).run()}
              aria-pressed={activeHeadingLevel === lvl}
              title={t(`slash.h${lvl}Label`)}
              className={cn(
                'h-6 rounded px-2 text-xs font-semibold transition-colors',
                activeHeadingLevel === lvl
                  ? 'bg-primary/15 text-primary'
                  : 'text-muted-foreground hover:bg-muted hover:text-foreground',
              )}
              data-testid={`wysiwyg-style-h${lvl}`}
            >
              H{lvl}
            </button>
          ))}
        </div>

        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              className="inline-flex h-7 items-center gap-1 rounded-md border border-border/60 bg-background/70 px-2 text-xs font-medium text-foreground transition-colors hover:bg-muted xl:border-transparent xl:bg-transparent xl:px-1.5"
              title={t('wysiwygToolbar.textStyle')}
              data-testid="wysiwyg-style-dropdown"
            >
              <span className="xl:hidden">{activeStyleLabel}</span>
              <span className="hidden text-[11px] text-muted-foreground xl:inline">
                {activeHeadingLevel === 4 ? 'H4' : ''}
              </span>
              <ChevronDown className="size-3 opacity-70" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-44">
            <DropdownMenuItem
              className="cursor-pointer justify-between text-xs"
              onClick={() => editor.chain().focus().setParagraph().run()}
            >
              <span>{t('wysiwygSlash.paragraph')}</span>
              {activeHeadingLevel === 0 && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between text-base font-bold"
              onClick={() => editor.chain().focus().setHeading({ level: 1 }).run()}
            >
              <span>{t('slash.h1Label')}</span>
              {activeHeadingLevel === 1 && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between text-sm font-bold"
              onClick={() => editor.chain().focus().setHeading({ level: 2 }).run()}
            >
              <span>{t('slash.h2Label')}</span>
              {activeHeadingLevel === 2 && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between text-xs font-semibold"
              onClick={() => editor.chain().focus().setHeading({ level: 3 }).run()}
            >
              <span>{t('slash.h3Label')}</span>
              {activeHeadingLevel === 3 && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer justify-between text-xs font-medium"
              onClick={() => editor.chain().focus().setHeading({ level: 4 }).run()}
            >
              <span>{t('wysiwygToolbar.h4Label')}</span>
              {activeHeadingLevel === 4 && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <span className="mx-1 h-4 w-px bg-border/80" aria-hidden="true" />

        {/* 4. Inline Formatting + Clear Formatting */}
        <ToolbarIconBtn
          active={editor.isActive('bold')}
          title={`${t('toolbar.bold')} (Ctrl+B)`}
          onClick={() => editor.chain().focus().toggleBold().run()}
          testId="wysiwyg-btn-bold"
        >
          <Bold className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('italic')}
          title={`${t('toolbar.italic')} (Ctrl+I)`}
          onClick={() => editor.chain().focus().toggleItalic().run()}
          testId="wysiwyg-btn-italic"
        >
          <Italic className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('strike')}
          title={t('toolbar.strikethrough')}
          onClick={() => editor.chain().focus().toggleStrike().run()}
          testId="wysiwyg-btn-strike"
        >
          <Strikethrough className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('highlight')}
          title={t('wysiwyg.highlight')}
          onClick={() => editor.chain().focus().toggleHighlight().run()}
          testId="wysiwyg-btn-highlight"
        >
          <Highlighter className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('code')}
          title={t('toolbar.inlineCode')}
          onClick={() => editor.chain().focus().toggleCode().run()}
          testId="wysiwyg-btn-inline-code"
        >
          <Code className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          title={t('wysiwygToolbar.clearFormatting')}
          onClick={() => editor.chain().focus().unsetAllMarks().clearNodes().run()}
          testId="wysiwyg-btn-clear-format"
        >
          <RemoveFormatting className="size-3.5" />
        </ToolbarIconBtn>

        <span className="mx-1 h-4 w-px bg-border/80" aria-hidden="true" />

        {/* 5. Lists, Quote & Divider */}
        <ToolbarIconBtn
          active={editor.isActive('bulletList')}
          title={t('toolbar.bulletListTooltip')}
          onClick={() => editor.chain().focus().toggleBulletList().run()}
          testId="wysiwyg-btn-bullet-list"
        >
          <List className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('orderedList')}
          title={t('toolbar.orderedListTooltip')}
          onClick={() => editor.chain().focus().toggleOrderedList().run()}
          testId="wysiwyg-btn-ordered-list"
        >
          <ListOrdered className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('taskList')}
          title={t('toolbar.taskListTooltip')}
          onClick={() => editor.chain().focus().toggleTaskList().run()}
          testId="wysiwyg-btn-task-list"
        >
          <ListChecks className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          active={editor.isActive('blockquote')}
          title={t('toolbar.blockquoteTooltip')}
          onClick={() => editor.chain().focus().toggleBlockquote().run()}
          testId="wysiwyg-btn-quote"
        >
          <Quote className="size-3.5" />
        </ToolbarIconBtn>
        <ToolbarIconBtn
          title={t('toolbar.horizontalRuleTooltip')}
          onClick={() => editor.chain().focus().setHorizontalRule().run()}
          className="hidden 2xl:inline-flex"
          testId="wysiwyg-btn-hr"
        >
          <Minus className="size-3.5" />
        </ToolbarIconBtn>

        <span className="mx-1 hidden h-4 w-px bg-border/80 md:inline-block" aria-hidden="true" />

        {/* 6. Direct High-Frequency Rich Insert Actions (matching Split-Mode discoverability) */}
        <ToolbarIconBtn
          active={editor.isActive('link')}
          title={`${t('toolbar.link')} (Ctrl+K)`}
          onClick={onOpenLinkPicker}
          className="hidden md:inline-flex"
          testId="wysiwyg-btn-link"
        >
          <Link2 className="size-3.5" />
        </ToolbarIconBtn>

        <ToolbarIconBtn
          active={editor.isActive('table')}
          title={t('toolbar.tableTooltip')}
          onClick={insertTable}
          className="hidden md:inline-flex"
          testId="wysiwyg-btn-table"
        >
          <TableIcon className="size-3.5" />
        </ToolbarIconBtn>

        {/* Callout Quick Dropdown */}
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              title={t('wysiwygSlash.callout')}
              aria-label={t('wysiwygSlash.callout')}
              data-testid="wysiwyg-btn-callout"
              className={cn(
                'hidden h-7 items-center gap-0.5 rounded-md px-1.5 text-xs transition-colors lg:inline-flex',
                editor.isActive('callout')
                  ? 'bg-primary/15 text-primary'
                  : 'text-foreground/80 hover:bg-muted hover:text-foreground',
              )}
            >
              <MessageSquareWarning className="size-3.5" />
              <ChevronDown className="size-2.5 opacity-60" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-40">
            {CALLOUT_CHOICES.map((c) => {
              const Icon = c.icon
              return (
                <DropdownMenuItem
                  key={c.kind}
                  className="cursor-pointer gap-2 text-xs"
                  onClick={() => insertCallout(c.kind)}
                >
                  <Icon className={cn('size-3.5', c.colorClass)} />
                  <span>{t(c.labelKey)}</span>
                </DropdownMenuItem>
              )
            })}
          </DropdownMenuContent>
        </DropdownMenu>

        <ToolbarIconBtn
          active={editor.isActive('codeBlock')}
          title={t('toolbar.codeBlockTooltip')}
          onClick={() => editor.chain().focus().toggleCodeBlock().run()}
          className="hidden lg:inline-flex"
          testId="wysiwyg-btn-codeblock"
        >
          <Code2 className="size-3.5" />
        </ToolbarIconBtn>

        {/* Math Formula Quick Dropdown */}
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              title={t('mathCard.blockTitle')}
              aria-label={t('mathCard.blockTitle')}
              data-testid="wysiwyg-btn-math"
              className="hidden h-7 items-center gap-0.5 rounded-md px-1.5 text-xs text-foreground/80 transition-colors hover:bg-muted hover:text-foreground lg:inline-flex"
            >
              <Sigma className="size-3.5" />
              <ChevronDown className="size-2.5 opacity-60" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-44">
            <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={insertBlockMath}>
              <Sigma className="size-3.5 text-muted-foreground" />
              <span>{t('mathCard.blockTitle')}</span>
            </DropdownMenuItem>
            <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={insertInlineMath}>
              <Sigma className="size-3.5 text-muted-foreground" />
              <span>{t('wysiwygSlash.inlineMath')}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        {/* Mermaid Diagram Quick Dropdown */}
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              title={t('mermaidCard.title')}
              aria-label={t('mermaidCard.title')}
              data-testid="wysiwyg-btn-mermaid"
              className="hidden h-7 items-center gap-0.5 rounded-md px-1.5 text-xs text-foreground/80 transition-colors hover:bg-muted hover:text-foreground lg:inline-flex"
            >
              <GitBranch className="size-3.5" />
              <ChevronDown className="size-2.5 opacity-60" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-44">
            {MERMAID_CHOICES.map((tpl) => (
              <DropdownMenuItem
                key={tpl.id}
                className="cursor-pointer gap-2 text-xs"
                onClick={() => insertMermaid(tpl.code)}
              >
                <Workflow className="size-3.5 text-muted-foreground" />
                <span>{t(tpl.labelKey)}</span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>

        {canUpload && (
          <ToolbarIconBtn
            title={t('wysiwygSlash.uploadMedia')}
            onClick={onTriggerUpload}
            className="hidden px-2 md:inline-flex"
            testId="wysiwyg-btn-upload"
          >
            <Paperclip className="size-3.5" />
            <span className="hidden xl:inline">{t('toolbar.attachmentsButton')}</span>
          </ToolbarIconBtn>
        )}
      </div>

      {/* Right utility: Find & Replace */}
      <div className="flex shrink-0 items-center gap-1">
        <ToolbarIconBtn
          active={findOpen}
          title={`${t('wysiwygToolbar.findReplace')} (Ctrl+F)`}
          onClick={onToggleFind}
          className="px-2"
          testId="wysiwyg-btn-find-replace"
        >
          <Search className="size-3.5" />
          <span className="hidden lg:inline">{t('wysiwygToolbar.findReplaceShort')}</span>
        </ToolbarIconBtn>
      </div>
    </div>
  )

  if (subheaderRoot) {
    return createPortal(toolbarContent, subheaderRoot)
  }
  return toolbarContent
}
