import { Button } from '@/components/ui/button'
import { TooltipWrapper } from '@/components/TooltipWrapper'
import { uploadAsset } from '@/lib/api/assets'
import { mapApiError } from '@/lib/api/errors'
import { formatBytes } from '@/lib/config'
import { useSiteConfigStore } from '@/stores/siteConfig'
import pLimit from 'p-limit'
import { toast } from 'sonner'
import { attachmentMarkdown } from './attachmentMarkdown'
import { lowlightInstance } from './lowlightInstance'
import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight'
import Highlight from '@tiptap/extension-highlight'
import Image from '@tiptap/extension-image'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import { Table } from '@tiptap/extension-table'
import TableCell from '@tiptap/extension-table-cell'
import TableHeader from '@tiptap/extension-table-header'
import TableRow from '@tiptap/extension-table-row'
import TaskItem from '@tiptap/extension-task-item'
import TaskList from '@tiptap/extension-task-list'
import Typography from '@tiptap/extension-typography'
import { Markdown } from '@tiptap/markdown'
import { EditorContent, useEditor } from '@tiptap/react'
import { BubbleMenu } from '@tiptap/react/menus'
import StarterKit from '@tiptap/starter-kit'
import {
  Bold,
  CheckSquare,
  Code,
  Code2,
  Columns3,
  Heading1,
  Heading2,
  Heading3,
  Highlighter,
  Info,
  Italic,
  Link2,
  List,
  ListOrdered,
  Minus,
  Paperclip,
  Quote,
  Redo2,
  Rows3,
  Strikethrough,
  Table as TableIcon,
  Trash2,
  Undo2,
  Upload,
  Workflow,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

const FRONTMATTER_SPLIT_RE = /^(---\r?\n[\s\S]*?\r?\n---(?:\r?\n|$))/

function splitFrontmatter(markdown: string): { head: string; body: string } {
  const m = markdown.match(FRONTMATTER_SPLIT_RE)
  if (!m) return { head: '', body: markdown }
  return { head: m[1], body: markdown.slice(m[1].length) }
}

export interface WysiwygMarkdownEditorProps {
  initialValue?: string
  onChange: (newValue: string) => void
  spaceId: string
  nodeId: string
  parentId?: string
  spaceFileLimit?: number
  canUpload?: boolean
}

export default function WysiwygMarkdownEditor({
  initialValue = '',
  onChange,
  spaceId,
  parentId,
  spaceFileLimit,
  canUpload = true,
}: WysiwygMarkdownEditorProps) {
  const { t } = useTranslation('editor')
  const { head: initialFrontmatter, body: initialBody } = useMemo(
    () => splitFrontmatter(initialValue),
    [initialValue],
  )
  const frontmatterRef = useRef(initialFrontmatter)
  const onChangeRef = useRef(onChange)
  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const [dragActive, setDragActive] = useState(false)

  const globalFileLimit = useSiteConfigStore((s) => s.config.storage.globalMaxFileBytes)
  const maxAssetUploadSizeBytes = Math.min(
    spaceFileLimit || Infinity,
    globalFileLimit || Infinity,
  )
  const destination = useMemo(() => ({ spaceId, parentId }), [spaceId, parentId])

  const editor = useEditor({
    extensions: [
      StarterKit.configure({
        codeBlock: false,
      }),
      CodeBlockLowlight.configure({
        lowlight: lowlightInstance,
      }),
      Highlight.configure({ multicolor: false }),
      Link.configure({
        openOnClick: false,
        autolink: true,
        HTMLAttributes: {
          rel: 'noopener noreferrer nofollow',
        },
      }),
      Image.configure({
        allowBase64: false,
        HTMLAttributes: {
          class: 'rounded-lg border border-border/60 max-w-full h-auto my-3',
        },
      }),
      Table.configure({ resizable: false }),
      TableRow,
      TableHeader,
      TableCell,
      TaskList,
      TaskItem.configure({ nested: true }),
      Typography,
      Placeholder.configure({
        placeholder: t('wysiwyg.placeholder', {
          defaultValue: 'Write something inspiring, or use the toolbar to insert blocks…',
        }),
      }),
      Markdown.configure({
        indentation: { style: 'space', size: 2 },
      }),
    ],
    content: initialBody,
    contentType: 'markdown',
    editorProps: {
      attributes: {
        class: 'tiptap-wiki-editor prose dark:prose-invert max-w-none focus:outline-none',
        'data-testid': 'wysiwyg-editor-content',
      },
    },
    onUpdate: ({ editor: ed }) => {
      const md = ed.getMarkdown()
      onChangeRef.current(frontmatterRef.current + md)
    },
  })

  const insertUploadedMarkdown = useCallback(
    (snippet: string) => {
      if (!editor) return
      const imgMatch = snippet.trim().match(/^!\[([^\]]*)\]\(([^)]+)\)$/)
      if (imgMatch) {
        editor.chain().focus().setImage({ src: imgMatch[2], alt: imgMatch[1] }).run()
        return
      }
      const linkMatch = snippet.trim().match(/^\[([^\]]+)\]\(([^)]+)\)$/)
      if (linkMatch) {
        editor
          .chain()
          .focus()
          .insertContent(`<a href="${linkMatch[2]}">${linkMatch[1]}</a> `)
          .run()
        return
      }
      editor.chain().focus().insertContent(snippet).run()
    },
    [editor],
  )

  const uploadFiles = useCallback(
    async (files: File[]) => {
      if (!canUpload || files.length === 0) return
      const limit = pLimit(3)
      await Promise.all(
        files.map((file) =>
          limit(async () => {
            if (file.size > maxAssetUploadSizeBytes) {
              toast.error(
                t('markdownEditor.fileTooLarge', {
                  maxSize: formatBytes(maxAssetUploadSizeBytes),
                }),
              )
              return
            }
            try {
              const asset = await uploadAsset(destination, file)
              const snippet = attachmentMarkdown(asset.name, file.type, asset.file)
              insertUploadedMarkdown(snippet)
              toast.success(t('markdownEditor.uploadedToast', { filename: asset.name }))
            } catch (err) {
              toast.error(
                mapApiError(
                  err,
                  t('markdownEditor.uploadErrorFallback', { filename: file.name }),
                ).message,
              )
            }
          }),
        ),
      )
    },
    [canUpload, destination, insertUploadedMarkdown, maxAssetUploadSizeBytes, t],
  )

  const handleSetLink = useCallback(() => {
    if (!editor) return
    const previousUrl = (editor.getAttributes('link').href as string | undefined) ?? ''
    const url = window.prompt(t('toolbar.linkPrompt', { defaultValue: 'Enter URL' }), previousUrl)
    if (url === null) return
    if (url.trim() === '') {
      editor.chain().focus().extendMarkRange('link').unsetLink().run()
      return
    }
    editor.chain().focus().extendMarkRange('link').setLink({ href: url.trim() }).run()
  }, [editor, t])

  const handleDrop = useCallback(
    (e: React.DragEvent) => {
      if (!e.dataTransfer?.files?.length) return
      e.preventDefault()
      setDragActive(false)
      if (canUpload) {
        void uploadFiles(Array.from(e.dataTransfer.files))
      }
    },
    [canUpload, uploadFiles],
  )

  const handlePaste = useCallback(
    (e: React.ClipboardEvent) => {
      const files = Array.from(e.clipboardData?.files ?? [])
      if (files.length === 0) return
      e.preventDefault()
      if (canUpload) {
        void uploadFiles(files)
      }
    },
    [canUpload, uploadFiles],
  )

  if (!editor) return null

  const inTable = editor.isActive('table')

  return (
    <div
      className="relative flex h-full flex-col bg-background"
      onDragOver={(e) => {
        if (e.dataTransfer?.types?.includes('Files')) {
          e.preventDefault()
          setDragActive(true)
        }
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
          setDragActive(false)
        }
      }}
      onDrop={handleDrop}
      onPaste={handlePaste}
    >
      <input
        ref={fileInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          e.target.value = ''
          if (files.length > 0) void uploadFiles(files)
        }}
      />

      {dragActive && (
        <div className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center border-2 border-dashed border-primary bg-primary/10 backdrop-blur-[1px]">
          <div className="flex items-center gap-2 rounded-lg border bg-background/95 px-4 py-2.5 text-sm font-medium text-primary shadow-md">
            <Upload className="size-4" />
            <span>
              {canUpload
                ? t('markdownEditor.dropOverlayHint')
                : t('markdownEditor.uploadNoPermission')}
            </span>
          </div>
        </div>
      )}

      {/* Rich Block Formatting Toolbar */}
      <div className="flex flex-wrap items-center gap-0.5 border-b bg-muted/30 px-3 py-1.5">
        <TooltipWrapper label={t('toolbar.undoTooltip')}>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            disabled={!editor.can().undo()}
            onClick={() => editor.chain().focus().undo().run()}
          >
            <Undo2 className="size-3.5" />
          </Button>
        </TooltipWrapper>
        <TooltipWrapper label={t('toolbar.redoTooltip')}>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            disabled={!editor.can().redo()}
            onClick={() => editor.chain().focus().redo().run()}
          >
            <Redo2 className="size-3.5" />
          </Button>
        </TooltipWrapper>

        <span className="mx-1 h-4 w-px bg-border" />

        {([1, 2, 3] as const).map((lvl) => {
          const Icon = lvl === 1 ? Heading1 : lvl === 2 ? Heading2 : Heading3
          return (
            <Button
              key={lvl}
              type="button"
              variant={editor.isActive('heading', { level: lvl }) ? 'secondary' : 'ghost'}
              size="icon"
              className="h-7 w-7"
              onClick={() => editor.chain().focus().toggleHeading({ level: lvl }).run()}
              aria-label={`Heading ${lvl}`}
            >
              <Icon className="size-3.5" />
            </Button>
          )
        })}

        <span className="mx-1 h-4 w-px bg-border" />

        <Button
          type="button"
          variant={editor.isActive('bold') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleBold().run()}
          aria-label={t('toolbar.boldTooltip')}
        >
          <Bold className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('italic') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleItalic().run()}
          aria-label={t('toolbar.italicTooltip')}
        >
          <Italic className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('strike') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleStrike().run()}
          aria-label={t('toolbar.strikethroughTooltip')}
        >
          <Strikethrough className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('highlight') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleHighlight().run()}
          aria-label={t('toolbar.highlightTooltip', { defaultValue: 'Highlight' })}
        >
          <Highlighter className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('code') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleCode().run()}
          aria-label={t('toolbar.inlineCodeTooltip')}
        >
          <Code className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('link') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={handleSetLink}
          aria-label={t('toolbar.linkTooltip')}
        >
          <Link2 className="size-3.5" />
        </Button>

        <span className="mx-1 h-4 w-px bg-border" />

        <Button
          type="button"
          variant={editor.isActive('bulletList') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleBulletList().run()}
          aria-label={t('toolbar.bulletListTooltip')}
        >
          <List className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('orderedList') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleOrderedList().run()}
          aria-label={t('toolbar.orderedListTooltip')}
        >
          <ListOrdered className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('taskList') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleTaskList().run()}
          aria-label={t('toolbar.taskListTooltip')}
        >
          <CheckSquare className="size-3.5" />
        </Button>

        <span className="mx-1 h-4 w-px bg-border" />

        <Button
          type="button"
          variant={editor.isActive('blockquote') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleBlockquote().run()}
          aria-label={t('toolbar.blockquoteTooltip')}
        >
          <Quote className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-7 w-7"
          onClick={() =>
            editor
              .chain()
              .focus()
              .insertContent({
                type: 'blockquote',
                content: [
                  { type: 'paragraph', content: [{ type: 'text', text: '[!NOTE]' }] },
                  { type: 'paragraph', content: [{ type: 'text', text: 'Key takeaway…' }] },
                ],
              })
              .run()
          }
          aria-label={t('toolbar.calloutTooltip')}
        >
          <Info className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('codeBlock') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleCodeBlock().run()}
          aria-label={t('toolbar.codeBlockTooltip')}
        >
          <Code2 className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-7 w-7"
          onClick={() =>
            editor
              .chain()
              .focus()
              .setCodeBlock({ language: 'mermaid' })
              .insertContent('flowchart LR\n  A[Start] --> B[Done]')
              .run()
          }
          aria-label={t('toolbar.mermaidTooltip')}
        >
          <Workflow className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={inTable ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() =>
            editor.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()
          }
          aria-label={t('toolbar.tableTooltip')}
        >
          <TableIcon className="size-3.5" />
        </Button>
        {inTable && (
          <>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={() => editor.chain().focus().addRowAfter().run()}
              aria-label="Add row"
            >
              <Rows3 className="size-3.5" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={() => editor.chain().focus().addColumnAfter().run()}
              aria-label="Add column"
            >
              <Columns3 className="size-3.5" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7 text-destructive"
              onClick={() => editor.chain().focus().deleteTable().run()}
              aria-label="Delete table"
            >
              <Trash2 className="size-3.5" />
            </Button>
          </>
        )}
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().setHorizontalRule().run()}
          aria-label={t('toolbar.horizontalRuleTooltip')}
        >
          <Minus className="size-3.5" />
        </Button>
        {canUpload && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            onClick={() => fileInputRef.current?.click()}
            aria-label={t('toolbar.attachmentsButton')}
          >
            <Paperclip className="size-3.5" />
          </Button>
        )}
      </div>

      {/* Floating selection BubbleMenu */}
      <BubbleMenu
        editor={editor}
        className="flex items-center gap-0.5 rounded-lg border bg-popover p-1 shadow-lg"
      >
        <Button
          type="button"
          variant={editor.isActive('bold') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleBold().run()}
        >
          <Bold className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('italic') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleItalic().run()}
        >
          <Italic className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('strike') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleStrike().run()}
        >
          <Strikethrough className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('highlight') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleHighlight().run()}
        >
          <Highlighter className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('code') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={() => editor.chain().focus().toggleCode().run()}
        >
          <Code className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant={editor.isActive('link') ? 'secondary' : 'ghost'}
          size="icon"
          className="h-7 w-7"
          onClick={handleSetLink}
        >
          <Link2 className="size-3.5" />
        </Button>
      </BubbleMenu>

      {/* Visual Document Canvas */}
      <div className="custom-scrollbar min-h-0 flex-1 overflow-y-auto px-6 py-8 sm:px-12">
        <div className="mx-auto w-full max-w-[780px]">
          <EditorContent editor={editor} />
        </div>
      </div>
    </div>
  )
}
