import { TooltipWrapper } from '@/components/TooltipWrapper'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { useIsMobile } from '@/lib/useIsMobile'
import { cn } from '@/lib/utils'
import { useEditorStore } from '@/stores/editor'
import { useUserSettingsStore } from '@/stores/userSettings'
import {
  Bold,
  ClipboardPaste,
  ClipboardType,
  Code,
  Code2,
  Columns2,
  Eye,
  GitBranch,
  Highlighter,
  Italic,
  Link,
  List,
  ListChecks,
  ListOrdered,
  MessageSquareWarning,
  Minus,
  MoreHorizontal,
  Paperclip,
  Quote,
  Redo,
  Rows2,
  Sigma,
  SpellCheck,
  Strikethrough,
  Table,
  Undo,
  WrapText,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MarkdownEditorRef } from './MarkdownEditor'

type Props = {
  editorRef: React.RefObject<MarkdownEditorRef>
  uploadFile: (file: File) => Promise<void>
  previewVisible: boolean
  previewStacked: boolean
  onTogglePreview: () => void
  onTogglePreviewLayout: () => void
  canUndo?: boolean
  canRedo?: boolean
  registerAttachmentTrigger?: (trigger: (() => void) | null) => void
}

const MERMAID_TEMPLATES = [
  {
    id: 'flowchart',
    labelKey: 'toolbar.mermaidFlowchart',
    snippet: '```mermaid\nflowchart TD\n  A[Start] --> B{Decision}\n  B -->|Yes| C[Done]\n  B -->|No| D[Retry]\n```\n',
  },
  {
    id: 'sequence',
    labelKey: 'toolbar.mermaidSequence',
    snippet: '```mermaid\nsequenceDiagram\n  Alice->>Bob: Request\n  Bob-->>Alice: Response\n```\n',
  },
  {
    id: 'state',
    labelKey: 'toolbar.mermaidState',
    snippet: '```mermaid\nstateDiagram-v2\n  [*] --> Draft\n  Draft --> InReview\n  InReview --> Published\n```\n',
  },
  {
    id: 'er',
    labelKey: 'toolbar.mermaidEr',
    snippet: '```mermaid\nerDiagram\n  USER ||--o{ DOCUMENT : authors\n  SPACE ||--o{ DOCUMENT : contains\n```\n',
  },
] as const

const CALLOUT_TEMPLATES = [
  { id: 'note', marker: 'NOTE', labelKey: 'toolbar.calloutNote' },
  { id: 'tip', marker: 'TIP', labelKey: 'toolbar.calloutTip' },
  { id: 'important', marker: 'IMPORTANT', labelKey: 'toolbar.calloutImportant' },
  { id: 'warning', marker: 'WARNING', labelKey: 'toolbar.calloutWarning' },
  { id: 'caution', marker: 'CAUTION', labelKey: 'toolbar.calloutCaution' },
] as const

export default function MarkdownToolbar({
  editorRef,
  uploadFile,
  previewVisible,
  previewStacked,
  onTogglePreview,
  onTogglePreviewLayout,
  canUndo = false,
  canRedo = false,
  registerAttachmentTrigger,
}: Props) {
  const { t } = useTranslation('editor')
  const lineWrap = useEditorStore((s) => s.lineWrap)
  const toggleLineWrap = useEditorStore((s) => s.toggleLineWrap)
  const spellcheck = useEditorStore((s) => s.spellcheck)
  const toggleSpellcheck = useEditorStore((s) => s.toggleSpellcheck)
  const autoSave = useUserSettingsStore((s) => s.autoSave)
  const toggleAutoSave = useUserSettingsStore((s) => s.toggleAutoSave)
  const autoSaveStatus = useEditorStore((s) => s.autoSaveStatus)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const [uploadingAttachment, setUploadingAttachment] = useState(false)
  const [linkDialogOpen, setLinkDialogOpen] = useState(false)
  const [linkText, setLinkText] = useState('')
  const [linkUrl, setLinkUrl] = useState('')
  const isMobile = useIsMobile()

  useEffect(() => {
    registerAttachmentTrigger?.(() => fileInputRef.current?.click())
    return () => {
      registerAttachmentTrigger?.(null)
    }
  }, [registerAttachmentTrigger])

  const handleOpenLinkDialog = () => {
    const view = editorRef.current?.editorViewRef.current
    const selectedText = view
      ? view.state.doc.sliceString(
          view.state.selection.main.from,
          view.state.selection.main.to,
        )
      : ''
    setLinkText(selectedText)
    setLinkUrl('')
    setLinkDialogOpen(true)
  }

  const handleInsertLink = (e: React.FormEvent) => {
    e.preventDefault()
    const cleanUrl = linkUrl.trim()
    if (!cleanUrl) return
    const label = linkText.trim() || cleanUrl
    editorRef.current?.replaceSelection(`[${label}](${cleanUrl})`)
    setLinkDialogOpen(false)
  }

  const handleAttachmentSelected = async (files: FileList | null) => {
    if (!files || files.length === 0) return
    setUploadingAttachment(true)
    try {
      for (const file of Array.from(files)) {
        await uploadFile(file)
      }
    } finally {
      setUploadingAttachment(false)
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const [tablePickerOpen, setTablePickerOpen] = useState(false)
  const [hovered, setHovered] = useState<{ col: number; row: number } | null>(
    null,
  )

  const buildTableMarkdown = (cols: number, rows: number): string => {
    const header =
      '| ' +
      Array.from({ length: cols }, (_, i) => `Header ${i + 1}`).join(' | ') +
      ' |'
    const divider = '|' + Array(cols).fill('----------').join('|') + '|'
    const row = '| ' + Array(cols).fill('Cell').join(' | ') + ' |'
    return [header, divider, ...Array(rows).fill(row)].join('\n')
  }

  return (
    <>
      <div className="markdown-toolbar">
        <TooltipWrapper
          label={t('toolbar.boldTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            onClick={() => editorRef.current?.insertWrappedText('**')}
            className="markdown-toolbar__button"
            data-testid="format-bold-button"
          >
            <Bold className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        <TooltipWrapper
          label={t('toolbar.italicTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            onClick={() => editorRef.current?.insertWrappedText('_')}
            className="markdown-toolbar__button"
            data-testid="format-italic-button"
          >
            <Italic className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        {!isMobile && (
          <TooltipWrapper
            label={t('toolbar.strikethroughTooltip')}
            side="top"
            align="center"
          >
            <Button
              variant="ghost"
              size="icon"
              onClick={() => editorRef.current?.insertWrappedText('~~')}
              className="markdown-toolbar__button"
            >
              <Strikethrough className="markdown-toolbar__icon" />
            </Button>
          </TooltipWrapper>
        )}
        {!isMobile && (
          <TooltipWrapper
            label={t('toolbar.highlightTooltip')}
            side="top"
            align="center"
          >
            <Button
              variant="ghost"
              size="icon"
              onClick={() => editorRef.current?.insertWrappedText('==')}
              className="markdown-toolbar__button"
              data-testid="format-highlight-button"
            >
              <Highlighter className="markdown-toolbar__icon" />
            </Button>
          </TooltipWrapper>
        )}
        <TooltipWrapper
          label={t('toolbar.linkTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            className="markdown-toolbar__button"
            onClick={handleOpenLinkDialog}
          >
            <Link className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        <div className="markdown-toolbar__separator" />
        {!isMobile && (
          <>
            <TooltipWrapper
              label={t('toolbar.heading1Tooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertHeading(1)}
              >
                H1
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.heading2Tooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertHeading(2)}
              >
                H2
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.heading3Tooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertHeading(3)}
              >
                H3
              </Button>
            </TooltipWrapper>
            <div className="markdown-toolbar__separator" />
            <TooltipWrapper
              label={t('toolbar.bulletListTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertLinePrefix('- ')}
                data-testid="format-bullet-list-button"
              >
                <List className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.orderedListTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertLinePrefix('1. ')}
                data-testid="format-ordered-list-button"
              >
                <ListOrdered className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.taskListTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertLinePrefix('- [ ] ')}
                data-testid="format-task-list-button"
              >
                <ListChecks className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.blockquoteTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertLinePrefix('> ')}
                data-testid="format-blockquote-button"
              >
                <Quote className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.horizontalRuleTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertAtCursor('\n---\n')}
                data-testid="format-hr-button"
              >
                <Minus className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <div className="markdown-toolbar__separator" />
            <DropdownMenu
              open={tablePickerOpen}
              onOpenChange={(open) => {
                setTablePickerOpen(open)
                if (!open) setHovered(null)
              }}
            >
              <TooltipWrapper
                label={t('toolbar.tableTooltip')}
                side="top"
                align="center"
              >
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="markdown-toolbar__button"
                  >
                    <Table className="markdown-toolbar__icon" />
                  </Button>
                </DropdownMenuTrigger>
              </TooltipWrapper>
              <DropdownMenuContent
                className="p-2"
                onCloseAutoFocus={(e) => e.preventDefault()}
              >
                <div className="text-muted-foreground mb-1 text-center text-xs">
                  {hovered
                    ? t('toolbar.tableSizeLabel', {
                        col: hovered.col,
                        row: hovered.row,
                      })
                    : t('toolbar.tableSizeSelect')}
                </div>
                <div
                  className="grid gap-0.5"
                  style={{ gridTemplateColumns: 'repeat(6, 1fr)' }}
                >
                  {Array.from({ length: 6 }, (_, rowIdx) =>
                    Array.from({ length: 6 }, (_, colIdx) => {
                      const col = colIdx + 1
                      const row = rowIdx + 1
                      const highlighted =
                        hovered && col <= hovered.col && row <= hovered.row
                      return (
                        <button
                          key={`${col}-${row}`}
                          type="button"
                          aria-label={t('toolbar.tableInsertAriaLabel', {
                            col,
                            row,
                          })}
                          className={`h-5 w-5 rounded-sm border transition-colors ${highlighted ? 'bg-primary border-primary' : 'border-border hover:bg-accent bg-transparent'}`}
                          onFocus={() => setHovered({ col, row })}
                          onBlur={() => setHovered(null)}
                          onMouseEnter={() => setHovered({ col, row })}
                          onMouseLeave={() => setHovered(null)}
                          onClick={() => {
                            editorRef.current?.insertAtCursor(
                              buildTableMarkdown(col, row),
                            )
                            setTablePickerOpen(false)
                            setHovered(null)
                          }}
                        />
                      )
                    }),
                  )}
                </div>
              </DropdownMenuContent>
            </DropdownMenu>
            <TooltipWrapper
              label={t('toolbar.mathBlockTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                onClick={() => editorRef.current?.insertWrappedText('$$\n', '\n$$')}
                data-testid="format-math-button"
              >
                <Sigma className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <DropdownMenu>
              <TooltipWrapper
                label={t('toolbar.mermaidTooltip')}
                side="top"
                align="center"
              >
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="markdown-toolbar__button"
                    data-testid="format-mermaid-menu"
                  >
                    <GitBranch className="markdown-toolbar__icon" />
                  </Button>
                </DropdownMenuTrigger>
              </TooltipWrapper>
              <DropdownMenuContent
                align="start"
                onCloseAutoFocus={(e) => e.preventDefault()}
              >
                {MERMAID_TEMPLATES.map((tpl) => (
                  <DropdownMenuItem
                    key={tpl.id}
                    onSelect={() => editorRef.current?.insertAtCursor(tpl.snippet)}
                  >
                    {t(tpl.labelKey)}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
            <DropdownMenu>
              <TooltipWrapper
                label={t('toolbar.calloutTooltip')}
                side="top"
                align="center"
              >
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="markdown-toolbar__button"
                    data-testid="format-callout-menu"
                  >
                    <MessageSquareWarning className="markdown-toolbar__icon" />
                  </Button>
                </DropdownMenuTrigger>
              </TooltipWrapper>
              <DropdownMenuContent
                align="start"
                onCloseAutoFocus={(e) => e.preventDefault()}
              >
                {CALLOUT_TEMPLATES.map((tpl) => (
                  <DropdownMenuItem
                    key={tpl.id}
                    onSelect={() =>
                      editorRef.current?.insertAtCursor(`> [!${tpl.marker}]\n> `)
                    }
                  >
                    {t(tpl.labelKey)}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          </>
        )}
        <TooltipWrapper
          label={t('toolbar.codeBlockTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            className="markdown-toolbar__button"
            onClick={() =>
              editorRef.current?.insertWrappedText('```\n', '\n```')
            }
          >
            <Code className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        <TooltipWrapper
          label={t('toolbar.inlineCodeTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            className="markdown-toolbar__button"
            data-testid="format-inline-code-button"
            onClick={() => editorRef.current?.insertWrappedText('`')}
          >
            <Code2 className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        <TooltipWrapper
          label={t('toolbar.imageTooltip')}
          side="top"
          align="center"
        >
          <Button
            data-testid="open-asset-manager-button"
            variant="ghost"
            size={isMobile ? 'icon' : 'sm'}
            aria-label={t('toolbar.imageTooltip')}
            disabled={uploadingAttachment}
            onClick={() => fileInputRef.current?.click()}
            className="markdown-toolbar__button"
          >
            <Paperclip className="markdown-toolbar__icon" />
            {!isMobile && t('toolbar.attachmentsButton')}
          </Button>
        </TooltipWrapper>
        {!isMobile && (
          <>
            <div className="markdown-toolbar__separator" />
            <TooltipWrapper
              label={t('toolbar.pasteRichTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                data-testid="paste-rich-button"
                onClick={() => editorRef.current?.pasteRich()}
              >
                <ClipboardType className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t('toolbar.pastePlainTooltip')}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                data-testid="paste-plain-button"
                onClick={() => editorRef.current?.pastePlain()}
              >
                <ClipboardPaste className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
          </>
        )}
        <div className="markdown-toolbar__separator max-sm:hidden" />
        <TooltipWrapper
          label={t('toolbar.undoTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            onClick={() => editorRef.current?.undo()}
            className="markdown-toolbar__button"
            disabled={!canUndo}
          >
            <Undo className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        <TooltipWrapper
          label={t('toolbar.redoTooltip')}
          side="top"
          align="center"
        >
          <Button
            variant="ghost"
            size="icon"
            onClick={() => editorRef.current?.redo()}
            className="markdown-toolbar__button"
            disabled={!canRedo}
          >
            <Redo className="markdown-toolbar__icon" />
          </Button>
        </TooltipWrapper>
        {!isMobile && (
          <TooltipWrapper
            label={t(
              lineWrap
                ? 'toolbar.lineWrapDisableTooltip'
                : 'toolbar.lineWrapEnableTooltip',
            )}
            side="top"
            align="center"
          >
            <Button
              variant="ghost"
              size="icon"
              onClick={toggleLineWrap}
              className={cn('markdown-toolbar__button', {
                'markdown-toolbar__button--active': lineWrap,
              })}
              data-testid="toggle-line-wrap-button"
            >
              <WrapText className="markdown-toolbar__icon" />
            </Button>
          </TooltipWrapper>
        )}
        {!isMobile && (
          <TooltipWrapper
            label={t(
              spellcheck
                ? 'toolbar.spellcheckDisableTooltip'
                : 'toolbar.spellcheckEnableTooltip',
            )}
            side="top"
            align="center"
          >
            <Button
              variant="ghost"
              size="icon"
              onClick={toggleSpellcheck}
              className={cn('markdown-toolbar__button', {
                'markdown-toolbar__button--active': spellcheck,
              })}
              aria-pressed={spellcheck}
              aria-label={t(
                spellcheck
                  ? 'toolbar.spellcheckDisableTooltip'
                  : 'toolbar.spellcheckEnableTooltip',
              )}
              data-testid="toggle-spellcheck-button"
            >
              <SpellCheck className="markdown-toolbar__icon" />
            </Button>
          </TooltipWrapper>
        )}
        {isMobile && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="markdown-toolbar__button"
                aria-label={t('toolbar.moreOptionsAriaLabel')}
              >
                <MoreHorizontal className="markdown-toolbar__icon" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent
              align="end"
              onCloseAutoFocus={(e) => e.preventDefault()}
            >
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertWrappedText('~~')}
              >
                <Strikethrough size={14} />
                {t('toolbar.strikethrough')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertWrappedText('==')}
              >
                <Highlighter size={14} />
                {t('toolbar.highlight')}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertHeading(1)}
              >
                <span className="w-4 text-center text-xs font-bold">H1</span>
                {t('toolbar.heading1')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertHeading(2)}
              >
                <span className="w-4 text-center text-xs font-bold">H2</span>
                {t('toolbar.heading2')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertHeading(3)}
              >
                <span className="w-4 text-center text-xs font-bold">H3</span>
                {t('toolbar.heading3')}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertLinePrefix('- ')}
              >
                <List size={14} />
                {t('toolbar.bulletListTooltip')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertLinePrefix('1. ')}
              >
                <ListOrdered size={14} />
                {t('toolbar.orderedListTooltip')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertLinePrefix('- [ ] ')}
              >
                <ListChecks size={14} />
                {t('toolbar.taskListTooltip')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertLinePrefix('> ')}
              >
                <Quote size={14} />
                {t('toolbar.blockquoteTooltip')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertAtCursor('\n---\n')}
              >
                <Minus size={14} />
                {t('toolbar.horizontalRuleTooltip')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.insertWrappedText('$$\n', '\n$$')}
              >
                <Sigma size={14} />
                {t('toolbar.mathBlockTooltip')}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onSelect={() =>
                  editorRef.current?.insertAtCursor(buildTableMarkdown(3, 3))
                }
              >
                <Table size={14} />
                {t('toolbar.insertTable')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() =>
                  editorRef.current?.insertAtCursor(MERMAID_TEMPLATES[0].snippet)
                }
              >
                <GitBranch size={14} />
                {t('toolbar.mermaidFlowchart')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() =>
                  editorRef.current?.insertAtCursor('> [!NOTE]\n> ')
                }
              >
                <MessageSquareWarning size={14} />
                {t('toolbar.calloutNote')}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={() => editorRef.current?.pasteRich()}>
                <ClipboardType size={14} />
                {t('toolbar.pasteRich')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => editorRef.current?.pastePlain()}
              >
                <ClipboardPaste size={14} />
                {t('toolbar.pastePlain')}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuCheckboxItem
                checked={lineWrap}
                onCheckedChange={(checked) => {
                  if (checked !== lineWrap) toggleLineWrap()
                }}
              >
                {t('toolbar.lineWrap')}
              </DropdownMenuCheckboxItem>
              <DropdownMenuCheckboxItem
                checked={spellcheck}
                onCheckedChange={(checked) => {
                  if (checked !== spellcheck) toggleSpellcheck()
                }}
              >
                {t('toolbar.spellcheck')}
              </DropdownMenuCheckboxItem>
              <DropdownMenuSeparator />
              <DropdownMenuCheckboxItem
                checked={autoSave}
                onCheckedChange={(checked) => {
                  if (checked !== autoSave) toggleAutoSave()
                }}
              >
                {t('toolbar.autoSave')}
                {autoSaveStatus === 'paused' && (
                  <span className="text-muted-foreground ml-auto text-xs">
                    {t('toolbar.autoSavePaused')}
                  </span>
                )}
              </DropdownMenuCheckboxItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {!isMobile && (
          <>
            <div className="markdown-toolbar__separator" />
            <TooltipWrapper
              label={t(
                previewStacked
                  ? 'toolbar.previewSplitTooltip'
                  : 'toolbar.previewStackedTooltip',
              )}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                onClick={onTogglePreviewLayout}
                className={cn(
                  'markdown-toolbar__button markdown-toolbar__button--desktop-only',
                  {
                    'markdown-toolbar__button--active': previewStacked,
                  },
                )}
              >
                {previewStacked ? (
                  <Columns2 className="markdown-toolbar__icon" />
                ) : (
                  <Rows2 className="markdown-toolbar__icon" />
                )}
              </Button>
            </TooltipWrapper>
            <TooltipWrapper
              label={t(
                previewVisible
                  ? 'toolbar.hidePreviewTooltip'
                  : 'toolbar.showPreviewTooltip',
              )}
              side="top"
              align="center"
            >
              <Button
                variant="ghost"
                size="icon"
                onClick={onTogglePreview}
                className={cn(
                  'markdown-toolbar__button markdown-toolbar__button--desktop-only',
                  {
                    'markdown-toolbar__button--active': previewVisible,
                  },
                )}
              >
                <Eye className="markdown-toolbar__icon" />
              </Button>
            </TooltipWrapper>
          </>
        )}
      </div>

      <input
        ref={fileInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => void handleAttachmentSelected(e.target.files)}
      />

      <Dialog open={linkDialogOpen} onOpenChange={setLinkDialogOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('linkInsertDialog.dialogTitle')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={handleInsertLink} className="space-y-3">
            <div className="space-y-1">
              <Label htmlFor="md-link-text">{t('linkInsertDialog.displayTextLabel')}</Label>
              <Input
                id="md-link-text"
                value={linkText}
                onChange={(e) => setLinkText(e.target.value)}
                placeholder={t('linkInsertDialog.textPlaceholder')}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="md-link-url">{t('linkInsertDialog.urlLabel')}</Label>
              <Input
                id="md-link-url"
                value={linkUrl}
                onChange={(e) => setLinkUrl(e.target.value)}
                placeholder={t('linkInsertDialog.urlPlaceholder')}
                required
                autoFocus
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setLinkDialogOpen(false)}>
                {t('linkInsertDialog.cancelButton')}
              </Button>
              <Button type="submit" disabled={!linkUrl.trim()}>
                {t('linkInsertDialog.insertButton')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
