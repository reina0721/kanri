import type { Editor } from '@tiptap/react'
import {
  AtSign,
  CheckSquare,
  ChevronRight,
  Code2,
  Columns2,
  Heading1,
  Heading2,
  Heading3,
  Info,
  Link2,
  List,
  ListOrdered,
  Minus,
  Paperclip,
  PenTool,
  Quote,
  RefreshCw,
  Sigma,
  Table as TableIcon,
  Table2,
  Type,
  Vote,
  Workflow,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

export interface WysiwygSlashCommand {
  id: string
  group: 'basic' | 'blocks' | 'workspace'
  labelKey: string
  detailKey: string
  keywords: string[]
  icon: typeof Heading1
  run: (editor: Editor) => void
}

interface SlashCommandMenuProps {
  editor: Editor | null
  canUpload: boolean
  onTriggerUpload: () => void
  onTriggerLinkPicker: () => void
  forceOpenAtPos?: { from: number; to: number; top: number; left: number } | null
  onCloseForceOpen?: () => void
}

interface SlashMenuState {
  open: boolean
  query: string
  from: number
  to: number
  top: number
  left: number
  openAbove: boolean
}

const SLASH_MENU_WIDTH_PX = 288
const SLASH_MENU_MAX_HEIGHT_PX = 336

export function SlashCommandMenu({
  editor,
  canUpload,
  onTriggerUpload,
  onTriggerLinkPicker,
  forceOpenAtPos,
  onCloseForceOpen,
}: SlashCommandMenuProps) {
  const { t } = useTranslation('editor')
  const [menu, setMenu] = useState<SlashMenuState>({
    open: false,
    query: '',
    from: 0,
    to: 0,
    top: 0,
    left: 0,
    openAbove: false,
  })
  const [selectedIndex, setSelectedIndex] = useState(0)
  const containerRef = useRef<HTMLDivElement | null>(null)

  const commands = useMemo<WysiwygSlashCommand[]>(() => {
    const items: WysiwygSlashCommand[] = [
      {
        id: 'paragraph',
        group: 'basic',
        labelKey: 'wysiwygSlash.paragraph',
        detailKey: 'wysiwygSlash.paragraphDesc',
        keywords: ['text', 'paragraph', 'p', '正文', '段落'],
        icon: Type,
        run: (ed) => ed.chain().focus().setParagraph().run(),
      },
      {
        id: 'h1',
        group: 'basic',
        labelKey: 'slash.h1Label',
        detailKey: 'slash.h1Detail',
        keywords: ['h1', 'heading1', 'title', '一级标题', '标题'],
        icon: Heading1,
        run: (ed) => ed.chain().focus().setHeading({ level: 1 }).run(),
      },
      {
        id: 'h2',
        group: 'basic',
        labelKey: 'slash.h2Label',
        detailKey: 'slash.h2Detail',
        keywords: ['h2', 'heading2', 'subtitle', '二级标题', '标题'],
        icon: Heading2,
        run: (ed) => ed.chain().focus().setHeading({ level: 2 }).run(),
      },
      {
        id: 'h3',
        group: 'basic',
        labelKey: 'slash.h3Label',
        detailKey: 'slash.h3Detail',
        keywords: ['h3', 'heading3', '三级标题', '标题'],
        icon: Heading3,
        run: (ed) => ed.chain().focus().setHeading({ level: 3 }).run(),
      },
      {
        id: 'bullet',
        group: 'basic',
        labelKey: 'slash.bulletLabel',
        detailKey: 'slash.bulletDetail',
        keywords: ['bullet', 'ul', 'list', '无序列表', '列表'],
        icon: List,
        run: (ed) => ed.chain().focus().toggleBulletList().run(),
      },
      {
        id: 'numbered',
        group: 'basic',
        labelKey: 'slash.numberedLabel',
        detailKey: 'slash.numberedDetail',
        keywords: ['numbered', 'ol', 'ordered', '有序列表'],
        icon: ListOrdered,
        run: (ed) => ed.chain().focus().toggleOrderedList().run(),
      },
      {
        id: 'task',
        group: 'basic',
        labelKey: 'slash.taskLabel',
        detailKey: 'slash.taskDetail',
        keywords: ['task', 'todo', 'checkbox', '任务列表', '待办'],
        icon: CheckSquare,
        run: (ed) => ed.chain().focus().toggleTaskList().run(),
      },
      {
        id: 'quote',
        group: 'basic',
        labelKey: 'slash.quoteLabel',
        detailKey: 'slash.quoteDetail',
        keywords: ['quote', 'blockquote', '引用'],
        icon: Quote,
        run: (ed) => ed.chain().focus().toggleBlockquote().run(),
      },
      {
        id: 'divider',
        group: 'basic',
        labelKey: 'slash.dividerLabel',
        detailKey: 'slash.dividerDetail',
        keywords: ['divider', 'hr', 'line', '分割线'],
        icon: Minus,
        run: (ed) => ed.chain().focus().setHorizontalRule().run(),
      },
      {
        id: 'callout',
        group: 'blocks',
        labelKey: 'wysiwygSlash.callout',
        detailKey: 'wysiwygSlash.calloutDesc',
        keywords: ['callout', 'note', 'tip', 'warning', 'alert', '提示卡', '提示'],
        icon: Info,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent({
              type: 'callout',
              attrs: { kind: 'note', title: '', syntax: 'github' },
              content: [{ type: 'paragraph' }],
            })
            .run(),
      },
      {
        id: 'table',
        group: 'blocks',
        labelKey: 'slash.tableLabel',
        detailKey: 'slash.tableDetail',
        keywords: ['table', 'grid', '表格'],
        icon: TableIcon,
        run: (ed) =>
          ed.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(),
      },
      {
        id: 'code',
        group: 'blocks',
        labelKey: 'slash.codeLabel',
        detailKey: 'slash.codeDetail',
        keywords: ['code', 'fence', 'snippet', '代码块'],
        icon: Code2,
        run: (ed) => ed.chain().focus().toggleCodeBlock().run(),
      },
      {
        id: 'mermaid',
        group: 'blocks',
        labelKey: 'slash.mermaidFlowLabel',
        detailKey: 'slash.mermaidFlowDetail',
        keywords: ['mermaid', 'diagram', 'flowchart', 'sequence', '流程图', '图表'],
        icon: Workflow,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent({
              type: 'mermaidBlock',
              attrs: {
                code: 'flowchart TD\n  A[Start] --> B[Next]',
              },
            })
            .run(),
      },
      {
        id: 'math',
        group: 'blocks',
        labelKey: 'slash.mathLabel',
        detailKey: 'slash.mathDetail',
        keywords: ['math', 'latex', 'katex', 'formula', 'equation', '公式', '数学'],
        icon: Sigma,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent({
              type: 'blockMath',
              attrs: { latex: '' },
            })
            .run(),
      },
      {
        id: 'inline-math',
        group: 'blocks',
        labelKey: 'wysiwygSlash.inlineMath',
        detailKey: 'wysiwygSlash.inlineMathDesc',
        keywords: ['inline', 'math', 'formula', '行内公式'],
        icon: Sigma,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent({
              type: 'inlineMath',
              attrs: { latex: '' },
            })
            .run(),
      },
      {
        id: 'wikilink',
        group: 'workspace',
        labelKey: 'wysiwygSlash.linkDocument',
        detailKey: 'wysiwygSlash.linkDocumentDesc',
        keywords: ['link', 'wiki', 'page', 'doc', '双链', '链接', '文档'],
        icon: Link2,
        run: () => onTriggerLinkPicker(),
      },
      {
        id: 'columns',
        group: 'blocks',
        labelKey: 'wysiwygSlash.columns',
        detailKey: 'wysiwygSlash.columnsDesc',
        keywords: ['columns', 'layout', 'split', '分栏', '多栏'],
        icon: Columns2,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent(':::columns\n\nColumn 1\n\n---\n\nColumn 2\n\n:::\n')
            .run(),
      },
      {
        id: 'details',
        group: 'blocks',
        labelKey: 'wysiwygSlash.details',
        detailKey: 'wysiwygSlash.detailsDesc',
        keywords: ['details', 'toggle', 'collapse', '折叠', '折叠块'],
        icon: ChevronRight,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent({
              type: 'toggleDetails',
              attrs: { summary: 'Toggle details', open: true },
              content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Details content...' }] }],
            })
            .run(),
      },
      {
        id: 'bookmark',
        group: 'workspace',
        labelKey: 'wysiwygSlash.linkDocument',
        detailKey: 'wysiwygSlash.linkDocumentDesc',
        keywords: ['bookmark', 'unfurl', 'url', 'card', '网页书签', '书签'],
        icon: Link2,
        run: (ed) => {
          ed.chain()
            .focus()
            .insertContent({
              type: 'bookmarkCard',
              attrs: { url: 'https://example.com' },
            })
            .run()
        },
      },
      {
        id: 'mention',
        group: 'workspace',
        labelKey: 'wysiwygSlash.mention',
        detailKey: 'wysiwygSlash.mentionDesc',
        keywords: ['mention', '@', 'user', 'date', '提及', '成员'],
        icon: AtSign,
        run: (ed) => ed.chain().focus().insertContent('@[Name](user:accountId) ').run(),
      },
      {
        id: 'poll',
        group: 'workspace',
        labelKey: 'wysiwygSlash.poll',
        detailKey: 'wysiwygSlash.pollDesc',
        keywords: ['poll', 'vote', '投票'],
        icon: Vote,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent(':::poll{title="Team Poll"}\n- Option A\n- Option B\n:::\n')
            .run(),
      },
      {
        id: 'synced',
        group: 'workspace',
        labelKey: 'wysiwygSlash.synced',
        detailKey: 'wysiwygSlash.syncedDesc',
        keywords: ['synced', 'sync', 'reuse', '同步块'],
        icon: RefreshCw,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent(':::synced{id="block-1"}\nShared synced content\n:::\n')
            .run(),
      },
      {
        id: 'bitable-embed',
        group: 'workspace',
        labelKey: 'wysiwygSlash.bitableEmbed',
        detailKey: 'wysiwygSlash.bitableEmbedDesc',
        keywords: ['bitable', 'base', 'embed', '多维表格', '嵌入'],
        icon: Table2,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent(':::bitable-view{nodeId="base_node_id" view="grid"}\n:::\n')
            .run(),
      },
      {
        id: 'whiteboard',
        group: 'blocks',
        labelKey: 'wysiwygSlash.whiteboard',
        detailKey: 'wysiwygSlash.whiteboardDesc',
        keywords: ['board', 'whiteboard', 'draw', 'canvas', '画板', '白板'],
        icon: PenTool,
        run: (ed) =>
          ed
            .chain()
            .focus()
            .insertContent(':::board{title="Whiteboard"}\n[]\n:::\n')
            .run(),
      },
    ]

    if (canUpload) {
      items.push({
        id: 'upload',
        group: 'workspace',
        labelKey: 'wysiwygSlash.uploadMedia',
        detailKey: 'wysiwygSlash.uploadMediaDesc',
        keywords: ['image', 'upload', 'file', 'attachment', '图片', '附件', '上传'],
        icon: Paperclip,
        run: () => onTriggerUpload(),
      })
    }
    return items
  }, [canUpload, onTriggerLinkPicker, onTriggerUpload])

  const filtered = useMemo(() => {
    const q = menu.query.trim().toLowerCase()
    if (!q) return commands
    return commands.filter((cmd) => {
      const label = t(cmd.labelKey).toLowerCase()
      const detail = t(cmd.detailKey).toLowerCase()
      return (
        label.includes(q) ||
        detail.includes(q) ||
        cmd.keywords.some((kw) => kw.toLowerCase().includes(q))
      )
    })
  }, [commands, menu.query, t])

  useEffect(() => {
    setSelectedIndex(0)
  }, [menu.query, menu.open])

  // Support programmatic open (e.g. from BlockHandle "+" button)
  useEffect(() => {
    if (!forceOpenAtPos) return
    const canvasEl = editor?.view.dom.closest('[data-wysiwyg-canvas]') as HTMLElement | null
    const canvasRect = canvasEl?.getBoundingClientRect()
    const maxLeft = canvasRect ? Math.max(8, canvasRect.width - SLASH_MENU_WIDTH_PX - 8) : 640
    const clampedLeft = Math.max(8, Math.min(forceOpenAtPos.left, maxLeft))
    const approxViewportY = canvasRect ? canvasRect.top + forceOpenAtPos.top : forceOpenAtPos.top
    const openAbove =
      typeof window !== 'undefined' && window.innerHeight - approxViewportY < SLASH_MENU_MAX_HEIGHT_PX
    setMenu({
      open: true,
      query: '',
      from: forceOpenAtPos.from,
      to: forceOpenAtPos.to,
      top: openAbove ? Math.max(8, forceOpenAtPos.top - 28) : forceOpenAtPos.top,
      left: clampedLeft,
      openAbove,
    })
  }, [forceOpenAtPos, editor])

  const closeMenu = useCallback(() => {
    setMenu((prev) => (prev.open ? { ...prev, open: false, query: '' } : prev))
    onCloseForceOpen?.()
  }, [onCloseForceOpen])

  const executeItem = useCallback(
    (item: WysiwygSlashCommand) => {
      if (!editor) return
      if (menu.to > menu.from) {
        editor.chain().focus().deleteRange({ from: menu.from, to: menu.to }).run()
      }
      closeMenu()
      item.run(editor)
    },
    [editor, menu.from, menu.to, closeMenu],
  )

  // Detect "/" trigger directly from ProseMirror selection updates
  useEffect(() => {
    if (!editor) return
    const updateTrigger = () => {
      const { state, view } = editor
      const { selection } = state
      if (!selection.empty || editor.isActive('codeBlock')) {
        if (!forceOpenAtPos) {
          setMenu((prev) => (prev.open ? { ...prev, open: false } : prev))
        }
        return
      }
      const $from = selection.$from
      const textBefore = $from.parent.textBetween(0, $from.parentOffset, undefined, '\ufffc')
      const match = /(?:^|\s)\/([^\s/]{0,24})$/.exec(textBefore)
      if (!match) {
        if (!forceOpenAtPos) {
          setMenu((prev) => (prev.open ? { ...prev, open: false } : prev))
        }
        return
      }
      const query = match[1] ?? ''
      const slashOffset = match[0].lastIndexOf('/')
      const from = $from.pos - (match[0].length - slashOffset)
      const to = $from.pos
      try {
        const coords = view.coordsAtPos($from.pos)
        const canvasEl = view.dom.closest('[data-wysiwyg-canvas]') as HTMLElement | null
        const parentRect = canvasEl?.getBoundingClientRect()
        const openAbove =
          typeof window !== 'undefined' &&
          window.innerHeight - coords.bottom < SLASH_MENU_MAX_HEIGHT_PX &&
          coords.top > SLASH_MENU_MAX_HEIGHT_PX * 0.6
        const top = parentRect
          ? openAbove
            ? Math.max(8, coords.top - parentRect.top - 6)
            : coords.bottom - parentRect.top + 6
          : coords.bottom + 6
        const rawLeft = parentRect ? coords.left - parentRect.left : coords.left
        const maxLeft = parentRect
          ? Math.max(8, parentRect.width - SLASH_MENU_WIDTH_PX - 8)
          : Math.max(8, rawLeft)
        const left = Math.max(8, Math.min(rawLeft, maxLeft))
        setMenu({ open: true, query, from, to, top, left, openAbove })
      } catch {
        // jsdom / detached view fallback
        setMenu({ open: true, query, from, to, top: 48, left: 16, openAbove: false })
      }
    }

    editor.on('update', updateTrigger)
    editor.on('selectionUpdate', updateTrigger)
    return () => {
      editor.off('update', updateTrigger)
      editor.off('selectionUpdate', updateTrigger)
    }
  }, [editor, forceOpenAtPos])

  // Keyboard navigation with strict CJK IME composition guard
  useEffect(() => {
    if (!menu.open || !editor) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        e.stopPropagation()
        setSelectedIndex((i) => (filtered.length > 0 ? (i + 1) % filtered.length : 0))
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        e.stopPropagation()
        setSelectedIndex((i) =>
          filtered.length > 0 ? (i - 1 + filtered.length) % filtered.length : 0,
        )
      } else if (e.key === 'Enter') {
        const chosen = filtered[selectedIndex]
        if (chosen) {
          e.preventDefault()
          e.stopPropagation()
          executeItem(chosen)
        }
      } else if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        closeMenu()
        editor.commands.focus()
      }
    }
    const onPointerDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        closeMenu()
      }
    }
    document.addEventListener('keydown', onKeyDown, true)
    document.addEventListener('mousedown', onPointerDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown, true)
      document.removeEventListener('mousedown', onPointerDown)
    }
  }, [menu.open, editor, filtered, selectedIndex, executeItem, closeMenu])

  if (!menu.open) return null

  const groups: Array<{ id: 'basic' | 'blocks' | 'workspace'; labelKey: string }> = [
    { id: 'basic', labelKey: 'wysiwygSlash.groupBasic' },
    { id: 'blocks', labelKey: 'wysiwygSlash.groupBlocks' },
    { id: 'workspace', labelKey: 'wysiwygSlash.groupWorkspace' },
  ]

  return (
    <div
      ref={containerRef}
      role="listbox"
      aria-label={t('wysiwygSlash.menuAria')}
      style={{
        top: menu.top,
        left: menu.left,
        transform: menu.openAbove ? 'translateY(-100%)' : undefined,
      }}
      className="absolute z-40 max-h-80 w-72 overflow-y-auto rounded-xl border border-border bg-popover p-1.5 text-popover-foreground shadow-xl custom-scrollbar"
      data-testid="wysiwyg-slash-menu"
    >
      {filtered.length === 0 ? (
        <p className="px-3 py-4 text-center text-xs text-muted-foreground">
          {t('wysiwygSlash.noMatches')}
        </p>
      ) : (
        groups.map((grp) => {
          const groupItems = filtered.filter((it) => it.group === grp.id)
          if (groupItems.length === 0) return null
          return (
            <div key={grp.id} className="mb-1 last:mb-0">
              <p className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                {t(grp.labelKey)}
              </p>
              {groupItems.map((item) => {
                const flatIndex = filtered.indexOf(item)
                const Icon = item.icon
                const active = flatIndex === selectedIndex
                return (
                  <button
                    key={item.id}
                    type="button"
                    role="option"
                    aria-selected={active}
                    onMouseEnter={() => setSelectedIndex(flatIndex)}
                    onMouseDown={(e) => {
                      e.preventDefault()
                      executeItem(item)
                    }}
                    data-testid={`wysiwyg-slash-item-${item.id}`}
                    className={`flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left transition-colors ${
                      active
                        ? 'bg-primary/12 text-foreground'
                        : 'text-foreground/90 hover:bg-muted/60'
                    }`}
                  >
                    <span className="flex size-7 shrink-0 items-center justify-center rounded-md border border-border/60 bg-background text-muted-foreground">
                      <Icon className="size-3.5" />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-xs font-medium">{t(item.labelKey)}</span>
                      <span className="block truncate text-[11px] text-muted-foreground">
                        {t(item.detailKey)}
                      </span>
                    </span>
                  </button>
                )
              })}
            </div>
          )
        })
      )}
    </div>
  )
}
