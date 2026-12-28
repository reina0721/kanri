'use client'

import type { QueryClient } from '@tanstack/react-query'
import type { Node as PmNode } from '@tiptap/pm/model'
import type { Editor, JSONContent } from '@tiptap/react'
import type { TFunction } from 'i18next'
import {
  AlertTriangle,
  AtSign,
  BarChart3,
  CheckSquare,
  ChevronRight,
  Code2,
  Columns2,
  Columns3,
  FilePlus2,
  FileText,
  Flame,
  Heading1,
  Heading2,
  Heading3,
  ImagePlus,
  Info,
  Layers,
  Lightbulb,
  Link2,
  List,
  ListOrdered,
  Minus,
  Quote,
  RefreshCw,
  Sigma,
  Table2,
  Workflow,
  type LucideIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { stripSuiteExtension } from '@/components/shell/FileSuiteIcon'
import { mapApiError } from '@/lib/api'
import { createSuiteNodeInstant } from '@/lib/creation/zeroModalCreate'
import type { SuiteEmbedKind } from './SuiteEmbedExtension'
import { SUGGESTING_BYPASS_META } from './SuggestingPlugin'

export type BlockCommandGroup = 'basic' | 'rich' | 'collab'

export interface BlockCommandContext {
  spaceId: string
  parentNodeId?: string
  locale: string
  t: TFunction
  queryClient: QueryClient
  router: { push: (href: string) => void }
  onTriggerUpload?: () => void
  onOpenLinkPicker?: () => void
  onTriggerMention?: () => void
}

export interface BlockCommandTarget {
  pos: number
  node: PmNode
  blockId?: string
}

export interface BlockCommandItem {
  id: string
  group: BlockCommandGroup
  icon: LucideIcon
  shortcut: string
  labelKey: string
  descKey: string
  keywords: string[]
  /**
   * Optional structured ProseMirror JSON content for atomic adjacent/in-place insertion.
   * When omitted, `run` handles the command (e.g. interactive modals, uploads, async creation).
   */
  buildContent?: (editor: Editor, ctx: BlockCommandContext) => JSONContent | null
  /** Executes the command at the current editor selection (used for slash menu & empty-paragraph replace). */
  run: (editor: Editor, ctx: BlockCommandContext) => void
}

export interface GetBlockCommandsOptions {
  compact?: boolean
  docSuiteEnabled: boolean
  defaultEmbedKind: SuiteEmbedKind | null
  hasSuiteEmbedNode: boolean
  hasUploadHandler: boolean
  hasLinkPickerHandler: boolean
  hasMentionHandler: boolean
}

function buildColumnsJson(editor: Editor, count: 2 | 3): JSONContent {
  if (editor.schema.nodes.columnList && editor.schema.nodes.column) {
    return {
      type: 'columnList',
      attrs: { cols: count },
      content: Array.from({ length: count }, () => ({
        type: 'column',
        content: [{ type: 'paragraph' }],
      })),
    }
  }
  return buildTableJson(1, count, false)
}

function buildTableJson(rows: number, cols: number, withHeaderRow: boolean): JSONContent {
  const rowNodes: JSONContent[] = []
  for (let r = 0; r < rows; r += 1) {
    const cellType = withHeaderRow && r === 0 ? 'tableHeader' : 'tableCell'
    const cells: JSONContent[] = []
    for (let c = 0; c < cols; c += 1) {
      cells.push({
        type: cellType,
        content: [{ type: 'paragraph' }],
      })
    }
    rowNodes.push({ type: 'tableRow', content: cells })
  }
  return { type: 'table', content: rowNodes }
}

function insertColumnsAtSelection(editor: Editor, count: 2 | 3): void {
  if (editor.schema.nodes.columnList && editor.schema.nodes.column) {
    if (typeof editor.commands.insertColumns === 'function') {
      editor.chain().focus().insertColumns(count).run()
      return
    }
    editor.chain().focus().insertContent(buildColumnsJson(editor, count)).run()
    return
  }
  editor.chain().focus().insertTable({ rows: 1, cols: count, withHeaderRow: false }).run()
}

export function getBlockCommands(opts: GetBlockCommandsOptions): BlockCommandItem[] {
  const items: BlockCommandItem[] = [
    {
      id: 'paragraph',
      group: 'basic',
      icon: FileText,
      shortcut: '/p',
      labelKey: 'cloudDocs.slash.paragraph',
      descKey: 'cloudDocs.slash.paragraphDesc',
      keywords: ['text', 'paragraph', 'p', '正文', '段落'],
      buildContent: () => ({ type: 'paragraph' }),
      run: (ed) => {
        ed.chain().focus().setParagraph().run()
      },
    },
    {
      id: 'h1',
      group: 'basic',
      icon: Heading1,
      shortcut: '/h1',
      labelKey: 'cloudDocs.slash.h1',
      descKey: 'cloudDocs.slash.h1Desc',
      keywords: ['h1', 'heading', 'title', '标题', '一级'],
      buildContent: () => ({ type: 'heading', attrs: { level: 1 } }),
      run: (ed) => {
        ed.chain().focus().setHeading({ level: 1 }).run()
      },
    },
    {
      id: 'h2',
      group: 'basic',
      icon: Heading2,
      shortcut: '/h2',
      labelKey: 'cloudDocs.slash.h2',
      descKey: 'cloudDocs.slash.h2Desc',
      keywords: ['h2', 'heading', 'subtitle', '二级', '标题'],
      buildContent: () => ({ type: 'heading', attrs: { level: 2 } }),
      run: (ed) => {
        ed.chain().focus().setHeading({ level: 2 }).run()
      },
    },
    {
      id: 'h3',
      group: 'basic',
      icon: Heading3,
      shortcut: '/h3',
      labelKey: 'cloudDocs.slash.h3',
      descKey: 'cloudDocs.slash.h3Desc',
      keywords: ['h3', 'heading', '三级', '标题'],
      buildContent: () => ({ type: 'heading', attrs: { level: 3 } }),
      run: (ed) => {
        ed.chain().focus().setHeading({ level: 3 }).run()
      },
    },
    {
      id: 'bullet',
      group: 'basic',
      icon: List,
      shortcut: '/ul',
      labelKey: 'cloudDocs.slash.bulletList',
      descKey: 'cloudDocs.slash.bulletListDesc',
      keywords: ['ul', 'bullet', 'list', '无序', '列表'],
      buildContent: () => ({
        type: 'bulletList',
        content: [{ type: 'listItem', content: [{ type: 'paragraph' }] }],
      }),
      run: (ed) => {
        ed.chain().focus().toggleBulletList().run()
      },
    },
    {
      id: 'ordered',
      group: 'basic',
      icon: ListOrdered,
      shortcut: '/ol',
      labelKey: 'cloudDocs.slash.orderedList',
      descKey: 'cloudDocs.slash.orderedListDesc',
      keywords: ['ol', 'ordered', 'number', '有序', '编号'],
      buildContent: () => ({
        type: 'orderedList',
        content: [{ type: 'listItem', content: [{ type: 'paragraph' }] }],
      }),
      run: (ed) => {
        ed.chain().focus().toggleOrderedList().run()
      },
    },
    {
      id: 'task',
      group: 'basic',
      icon: CheckSquare,
      shortcut: '/todo',
      labelKey: 'cloudDocs.slash.taskList',
      descKey: 'cloudDocs.slash.taskListDesc',
      keywords: ['todo', 'task', 'checkbox', 'check', '任务', '待办'],
      buildContent: () => ({
        type: 'taskList',
        content: [
          {
            type: 'taskItem',
            attrs: { checked: false },
            content: [{ type: 'paragraph' }],
          },
        ],
      }),
      run: (ed) => {
        ed.chain().focus().toggleTaskList().run()
      },
    },
    {
      id: 'quote',
      group: 'basic',
      icon: Quote,
      shortcut: '/quote',
      labelKey: 'cloudDocs.slash.blockquote',
      descKey: 'cloudDocs.slash.blockquoteDesc',
      keywords: ['quote', 'blockquote', '引用'],
      buildContent: () => ({
        type: 'blockquote',
        content: [{ type: 'paragraph' }],
      }),
      run: (ed) => {
        ed.chain().focus().toggleBlockquote().run()
      },
    },
    {
      id: 'divider',
      group: 'basic',
      icon: Minus,
      shortcut: '/hr',
      labelKey: 'cloudDocs.slash.divider',
      descKey: 'cloudDocs.slash.dividerDesc',
      keywords: ['hr', 'divider', 'line', '分割线'],
      buildContent: () => ({ type: 'horizontalRule' }),
      run: (ed) => {
        ed.chain().focus().setHorizontalRule().run()
      },
    },
    {
      id: 'table',
      group: 'rich',
      icon: Table2,
      shortcut: '/table',
      labelKey: 'cloudDocs.slash.table',
      descKey: 'cloudDocs.slash.tableDesc',
      keywords: ['table', 'grid', '表格'],
      buildContent: () => buildTableJson(3, 3, true),
      run: (ed) => {
        ed.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()
      },
    },
    {
      id: 'code',
      group: 'rich',
      icon: Code2,
      shortcut: '/code',
      labelKey: 'cloudDocs.slash.codeBlock',
      descKey: 'cloudDocs.slash.codeBlockDesc',
      keywords: ['code', 'fence', '代码'],
      buildContent: () => ({ type: 'codeBlock' }),
      run: (ed) => {
        ed.chain().focus().toggleCodeBlock().run()
      },
    },
    {
      id: 'callout-note',
      group: 'rich',
      icon: Info,
      shortcut: '/callout',
      labelKey: 'cloudDocs.slash.calloutNote',
      descKey: 'cloudDocs.slash.calloutNoteDesc',
      keywords: ['callout', 'note', 'info', '提示', '备注'],
      buildContent: () => ({
        type: 'callout',
        attrs: { kind: 'note', title: '' },
        content: [{ type: 'paragraph' }],
      }),
      run: (ed) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'callout',
            attrs: { kind: 'note', title: '' },
            content: [{ type: 'paragraph' }],
          })
          .run()
      },
    },
    {
      id: 'callout-tip',
      group: 'rich',
      icon: Lightbulb,
      shortcut: '/tip',
      labelKey: 'cloudDocs.slash.calloutTip',
      descKey: 'cloudDocs.slash.calloutTipDesc',
      keywords: ['callout', 'tip', '技巧', '提示'],
      buildContent: () => ({
        type: 'callout',
        attrs: { kind: 'tip', title: '' },
        content: [{ type: 'paragraph' }],
      }),
      run: (ed) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'callout',
            attrs: { kind: 'tip', title: '' },
            content: [{ type: 'paragraph' }],
          })
          .run()
      },
    },
    {
      id: 'callout-warning',
      group: 'rich',
      icon: AlertTriangle,
      shortcut: '/warn',
      labelKey: 'cloudDocs.slash.calloutWarning',
      descKey: 'cloudDocs.slash.calloutWarningDesc',
      keywords: ['callout', 'warning', '警告'],
      buildContent: () => ({
        type: 'callout',
        attrs: { kind: 'warning', title: '' },
        content: [{ type: 'paragraph' }],
      }),
      run: (ed) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'callout',
            attrs: { kind: 'warning', title: '' },
            content: [{ type: 'paragraph' }],
          })
          .run()
      },
    },
    {
      id: 'callout-caution',
      group: 'rich',
      icon: Flame,
      shortcut: '/danger',
      labelKey: 'cloudDocs.slash.calloutCaution',
      descKey: 'cloudDocs.slash.calloutCautionDesc',
      keywords: ['callout', 'caution', 'danger', '危险'],
      buildContent: () => ({
        type: 'callout',
        attrs: { kind: 'caution', title: '' },
        content: [{ type: 'paragraph' }],
      }),
      run: (ed) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'callout',
            attrs: { kind: 'caution', title: '' },
            content: [{ type: 'paragraph' }],
          })
          .run()
      },
    },
    {
      id: 'toggle',
      group: 'rich',
      icon: ChevronRight,
      shortcut: '/toggle',
      labelKey: 'cloudDocs.slash.toggle',
      descKey: 'cloudDocs.slash.toggleDesc',
      keywords: ['toggle', 'details', 'collapse', '折叠'],
      buildContent: () => ({
        type: 'toggleDetails',
        attrs: { summary: '', open: true },
        content: [{ type: 'paragraph' }],
      }),
      run: (ed) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'toggleDetails',
            attrs: { summary: '', open: true },
            content: [{ type: 'paragraph' }],
          })
          .run()
      },
    },
    {
      id: 'math',
      group: 'rich',
      icon: Sigma,
      shortcut: '/math',
      labelKey: 'cloudDocs.slash.math',
      descKey: 'cloudDocs.slash.mathDesc',
      keywords: ['math', 'latex', 'katex', 'formula', '公式'],
      buildContent: () => ({ type: 'blockMath', attrs: { latex: '' } }),
      run: (ed) => {
        ed.chain().focus().insertContent({ type: 'blockMath', attrs: { latex: '' } }).run()
      },
    },
    {
      id: 'mermaid',
      group: 'rich',
      icon: Workflow,
      shortcut: '/mermaid',
      labelKey: 'cloudDocs.slash.mermaid',
      descKey: 'cloudDocs.slash.mermaidDesc',
      keywords: ['mermaid', 'diagram', 'flowchart', 'sequence', '图表', '流程图'],
      buildContent: () => ({
        type: 'mermaidBlock',
        attrs: {
          code: 'flowchart TD\n  A[Start] --> B{Decision}\n  B -->|Yes| C[Done]\n  B -->|No| D[Iterate]',
        },
      }),
      run: (ed) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'mermaidBlock',
            attrs: {
              code: 'flowchart TD\n  A[Start] --> B{Decision}\n  B -->|Yes| C[Done]\n  B -->|No| D[Iterate]',
            },
          })
          .run()
      },
    },
    {
      id: '2cols',
      group: 'rich',
      icon: Columns2,
      shortcut: '/2cols',
      labelKey: 'cloudDocs.slash.twoColumns',
      descKey: 'cloudDocs.slash.twoColumnsDesc',
      keywords: ['2cols', 'columns', 'col', 'two', 'layout', '两栏', '分栏', '双栏'],
      buildContent: (ed) => buildColumnsJson(ed, 2),
      run: (ed) => insertColumnsAtSelection(ed, 2),
    },
    {
      id: '3cols',
      group: 'rich',
      icon: Columns3,
      shortcut: '/3cols',
      labelKey: 'cloudDocs.slash.threeColumns',
      descKey: 'cloudDocs.slash.threeColumnsDesc',
      keywords: ['3cols', 'columns', 'col', 'three', 'layout', '三栏', '分栏'],
      buildContent: (ed) => buildColumnsJson(ed, 3),
      run: (ed) => insertColumnsAtSelection(ed, 3),
    },
  ]

  if (!opts.compact) {
    if (opts.docSuiteEnabled) {
      items.push({
        id: 'subpage',
        group: 'collab',
        icon: FilePlus2,
        shortcut: '/page',
        labelKey: 'cloudDocs.slash.subpage',
        descKey: 'cloudDocs.slash.subpageDesc',
        keywords: ['subpage', 'page', 'child', 'nested', 'wiki', '子页面', '新建子文档'],
        run: (ed, ctx) => {
          if (!ctx.spaceId) return
          void createSuiteNodeInstant({
            spaceId: ctx.spaceId,
            parentId: ctx.parentNodeId || undefined,
            suiteKind: 'doc',
            locale: ctx.locale,
          })
            .then(async (created) => {
              const title = stripSuiteExtension(created.name)
              ed.chain()
                .focus()
                .insertContent([
                  { type: 'wikiLink', attrs: { target: created.name, alias: title } },
                  { type: 'text', text: ' ' },
                ])
                .run()
              await Promise.all([
                ctx.queryClient.invalidateQueries({ queryKey: ['tree', ctx.spaceId] }),
                ctx.parentNodeId
                  ? ctx.queryClient.invalidateQueries({
                      queryKey: ['tree', ctx.spaceId, ctx.parentNodeId, 'subpages'],
                    })
                  : Promise.resolve(),
              ])
              toast.success(
                ctx.t('cloudDocs.subpages.createdToast', {
                  name: title,
                }),
              )
              ctx.router.push(
                `/s/${encodeURIComponent(created.spaceId)}/${encodeURIComponent(created.nodeId)}?focusTitle=1`,
              )
            })
            .catch((err) => {
              toast.error(mapApiError(err, ctx.t('cloudDocs.subpages.createError')).message)
            })
        },
      })
    }

    if (opts.defaultEmbedKind && opts.hasSuiteEmbedNode) {
      const embedKind = opts.defaultEmbedKind
      items.push({
        id: 'embed',
        group: 'collab',
        icon: Layers,
        shortcut: '/embed',
        labelKey: 'cloudDocs.slash.embedSuite',
        descKey: 'cloudDocs.slash.embedSuiteDesc',
        keywords: [
          'embed',
          'suite',
          'bitable',
          'sheet',
          'form',
          'board',
          'whiteboard',
          'mindnote',
          '嵌入',
          '多维表',
          '表格',
          '表单',
          '白板',
          '思维导图',
        ],
        buildContent: (_ed, ctx) => ({
          type: 'suiteEmbed',
          attrs: {
            spaceId: ctx.spaceId,
            nodeId: '',
            embedKind,
            title: '',
            height: 420,
          },
        }),
        run: (ed, ctx) => {
          ed.chain()
            .focus()
            .insertContent({
              type: 'suiteEmbed',
              attrs: {
                spaceId: ctx.spaceId,
                nodeId: '',
                embedKind,
                title: '',
                height: 420,
              },
            })
            .run()
        },
      })
    }

    if (opts.docSuiteEnabled && opts.hasSuiteEmbedNode) {
      items.push({
        id: 'synced',
        group: 'collab',
        icon: RefreshCw,
        shortcut: '/sync',
        labelKey: 'cloudDocs.slash.syncedBlock',
        descKey: 'cloudDocs.slash.syncedBlockDesc',
        keywords: ['synced', 'sync', 'transclude', 'block', 'doc', '同步块', '引用文档'],
        buildContent: (_ed, ctx) => ({
          type: 'suiteEmbed',
          attrs: {
            spaceId: ctx.spaceId,
            nodeId: '',
            embedKind: 'synced_doc',
            title: '',
            height: 360,
          },
        }),
        run: (ed, ctx) => {
          ed.chain()
            .focus()
            .insertContent({
              type: 'suiteEmbed',
              attrs: {
                spaceId: ctx.spaceId,
                nodeId: '',
                embedKind: 'synced_doc',
                title: '',
                height: 360,
              },
            })
            .run()
        },
      })
    }

    if (opts.hasUploadHandler) {
      items.push({
        id: 'image',
        group: 'collab',
        icon: ImagePlus,
        shortcut: '/img',
        labelKey: 'cloudDocs.slash.image',
        descKey: 'cloudDocs.slash.imageDesc',
        keywords: ['image', 'img', 'file', 'upload', 'attachment', '图片', '附件'],
        run: (_ed, ctx) => {
          ctx.onTriggerUpload?.()
        },
      })
    }

    items.push({
      id: 'poll',
      group: 'collab',
      icon: BarChart3,
      shortcut: '/poll',
      labelKey: 'cloudDocs.slash.poll',
      descKey: 'cloudDocs.slash.pollDesc',
      keywords: ['poll', 'vote', 'survey', '投票'],
      buildContent: (_ed, ctx) => ({
        type: 'pollBlock',
        attrs: {
          pollId: `poll-${Date.now().toString(36)}`,
          title: ctx.t('cloudDocs.blocks.pollDefaultQuestion'),
          options: ['Option A', 'Option B'],
        },
      }),
      run: (ed, ctx) => {
        ed.chain()
          .focus()
          .insertContent({
            type: 'pollBlock',
            attrs: {
              pollId: `poll-${Date.now().toString(36)}`,
              title: ctx.t('cloudDocs.blocks.pollDefaultQuestion'),
              options: ['Option A', 'Option B'],
            },
          })
          .run()
      },
    })

    if (opts.hasLinkPickerHandler) {
      items.push({
        id: 'wiki',
        group: 'collab',
        icon: Link2,
        shortcut: '/link',
        labelKey: 'cloudDocs.slash.wikiLink',
        descKey: 'cloudDocs.slash.wikiLinkDesc',
        keywords: ['link', 'wiki', 'page', '双链', '链接'],
        run: (_ed, ctx) => {
          ctx.onOpenLinkPicker?.()
        },
      })
    }

    if (opts.hasMentionHandler) {
      items.push({
        id: 'mention',
        group: 'collab',
        icon: AtSign,
        shortcut: '/@',
        labelKey: 'cloudDocs.slash.mention',
        descKey: 'cloudDocs.slash.mentionDesc',
        keywords: ['mention', 'user', '@', '提及', '成员'],
        run: (_ed, ctx) => {
          ctx.onTriggerMention?.()
        },
      })
    }
  }

  return items
}

export function filterBlockCommands(
  items: BlockCommandItem[],
  rawQuery: string,
  t: TFunction,
): BlockCommandItem[] {
  const q = rawQuery.trim().toLowerCase()
  if (!q) return items
  return items.filter((it) => {
    const label = t(it.labelKey).toLowerCase()
    const desc = t(it.descKey).toLowerCase()
    return (
      label.includes(q) ||
      desc.includes(q) ||
      it.shortcut.toLowerCase().includes(q) ||
      it.keywords.some((kw) => kw.toLowerCase().includes(q))
    )
  })
}

/**
 * Re-resolves a block target by its unique `blockId` so concurrent Yjs edits never
 * shift `target.pos` onto a stale node. Falls back to validating `target.pos`.
 */
export function resolveBlockTarget(
  editor: Editor,
  target: BlockCommandTarget | null | undefined,
): { pos: number; node: PmNode } | null {
  if (!target) return null
  const { doc } = editor.state

  if (target.blockId) {
    let found: { pos: number; node: PmNode } | null = null
    doc.descendants((node, pos) => {
      if (found) return false
      if (node.attrs && node.attrs.blockId === target.blockId) {
        found = { pos, node }
        return false
      }
      return true
    })
    if (found) return found
  }

  if (target.pos >= 0 && target.pos < doc.content.size) {
    const nodeAtPos = doc.nodeAt(target.pos)
    if (nodeAtPos) {
      return { pos: target.pos, node: nodeAtPos }
    }
  }

  return null
}

export interface ExecuteBlockCommandArgs {
  editor: Editor
  item: BlockCommandItem
  ctx: BlockCommandContext
  /** Present when invoked from `[+]` gutter popover */
  target?: BlockCommandTarget | null
  insertSide?: 'below' | 'above'
  /** Present when invoked from `/` or `／` slash menu */
  slashRange?: { from: number; to: number } | null
}

/**
 * Unified atomic block execution engine:
 * - Slash mode: deletes `[from, to]` with `SUGGESTING_BYPASS_META: true` (preventing red
 *   strikethrough in Suggesting mode) and executes the block command.
 * - `[+]` Gutter mode:
 *   - Re-resolves target by `blockId` (Yjs-safe).
 *   - If target is an empty `<p>` and `insertSide !== 'above'`, replaces it in-place (zero orphan blank line).
 *   - Otherwise inserts structured JSON atomically adjacent below/above in one `.chain().focus()...run()`.
 */
export function executeBlockCommand({
  editor,
  item,
  ctx,
  target,
  insertSide = 'below',
  slashRange,
}: ExecuteBlockCommandArgs): void {
  if (!editor || editor.isDestroyed || !editor.isEditable) return

  // 1. Slash menu mode: bypass Suggesting delete mark when stripping "/query"
  if (slashRange && slashRange.to > slashRange.from) {
    const clampedFrom = Math.max(0, Math.min(slashRange.from, editor.state.doc.content.size))
    const clampedTo = Math.max(clampedFrom, Math.min(slashRange.to, editor.state.doc.content.size))
    if (clampedTo > clampedFrom) {
      const tr = editor.state.tr
        .delete(clampedFrom, clampedTo)
        .setMeta(SUGGESTING_BYPASS_META, true)
      editor.view.dispatch(tr)
    }
    item.run(editor, ctx)
    return
  }

  // 2. [+] Gutter Popover mode
  if (target) {
    const resolved = resolveBlockTarget(editor, target)
    if (!resolved) {
      item.run(editor, ctx)
      return
    }

    const { pos, node } = resolved
    const isEmptyParagraph = node.type.name === 'paragraph' && node.content.size === 0
    const structured = item.buildContent ? item.buildContent(editor, ctx) : null

    // Replace empty paragraph in-place (zero orphan blank line above!)
    if (isEmptyParagraph && insertSide !== 'above') {
      if (structured) {
        editor
          .chain()
          .focus()
          .insertContentAt({ from: pos, to: pos + node.nodeSize }, structured, {
            updateSelection: true,
          })
          .run()
      } else {
        const innerPos = Math.min(pos + 1, editor.state.doc.content.size)
        editor.chain().focus().setTextSelection(innerPos).run()
        item.run(editor, ctx)
      }
      return
    }

    // Insert adjacent below or above in ONE atomic transaction
    const insertPos =
      insertSide === 'above'
        ? pos
        : Math.min(pos + node.nodeSize, editor.state.doc.content.size)

    if (structured) {
      editor
        .chain()
        .focus()
        .insertContentAt(insertPos, structured, { updateSelection: true })
        .run()
      return
    }

    // Interactive/async commands (upload, link picker, mention, subpage):
    // insert a fresh paragraph at the adjacent position, focus inside it, then invoke.
    editor
      .chain()
      .focus()
      .insertContentAt(insertPos, { type: 'paragraph' }, { updateSelection: true })
      .run()
    item.run(editor, ctx)
    return
  }

  // 3. Fallback: execute at current selection
  item.run(editor, ctx)
}
