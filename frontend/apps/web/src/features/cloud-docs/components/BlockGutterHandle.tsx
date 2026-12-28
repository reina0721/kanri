'use client'

import { offset } from '@floating-ui/react'
import { useQueryClient } from '@tanstack/react-query'
import { DragHandle } from '@tiptap/extension-drag-handle-react'
import type { Node as PmNode } from '@tiptap/pm/model'
import type { Editor, JSONContent } from '@tiptap/react'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpToLine,
  CheckSquare,
  ChevronRight,
  Code2,
  Columns2,
  Columns3,
  Copy,
  GripVertical,
  Heading1,
  Heading2,
  Heading3,
  Link2,
  List,
  ListOrdered,
  MessageSquareQuote,
  Pilcrow,
  Plus,
  Sparkles,
  Trash2,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { isSuiteEnabled } from '@/lib/creation/zeroModalCreate'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  executeBlockCommand,
  getBlockCommands,
  resolveBlockTarget,
  type BlockCommandContext,
  type BlockCommandItem,
  type BlockCommandTarget,
} from '../extensions/blockCommands'
import type { SuiteEmbedKind } from '../extensions/SuiteEmbedExtension'
import '../i18n'
import { BlockCommandMenu } from './BlockCommandMenu'

export interface BlockGutterHandleProps {
  editor: Editor | null
  editable: boolean
  spaceId?: string
  parentNodeId?: string
  compact?: boolean
  onTriggerUpload?: () => void
  onOpenLinkPicker?: () => void
  onTriggerMention?: () => void
}

const ATOM_NODE_TYPES = new Set([
  'image',
  'mermaidBlock',
  'suiteEmbed',
  'horizontalRule',
  'pollBlock',
  'blockMath',
])

const EMBEDDABLE_SUITES: ReadonlyArray<{
  creationSuite: 'bitable' | 'sheet' | 'form' | 'whiteboard' | 'mindnote'
  embedKind: SuiteEmbedKind
}> = [
  { creationSuite: 'bitable', embedKind: 'bitable' },
  { creationSuite: 'sheet', embedKind: 'sheet' },
  { creationSuite: 'form', embedKind: 'form' },
  { creationSuite: 'whiteboard', embedKind: 'board' },
  { creationSuite: 'mindnote', embedKind: 'mindnote' },
]

function stripBlockIds(json: JSONContent): JSONContent {
  const next: JSONContent = { ...json }
  if (next.attrs && 'blockId' in next.attrs) {
    const rest = { ...next.attrs }
    delete rest.blockId
    next.attrs = rest
  }
  if (Array.isArray(next.content)) {
    next.content = next.content.map(stripBlockIds)
  }
  return next
}

function generateFallbackBlockId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID().slice(0, 12)
  }
  return `blk_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`
}

function toTarget(node: PmNode, pos: number): BlockCommandTarget {
  const blockId = typeof node.attrs?.blockId === 'string' ? node.attrs.blockId : undefined
  return { node, pos, blockId }
}

function findTopLevelBlockIndex(
  doc: PmNode,
  targetPos: number,
): { index: number; positions: Array<{ pos: number; node: PmNode }> } | null {
  const positions: Array<{ pos: number; node: PmNode }> = []
  let offsetPos = 0
  let matchIndex = -1
  for (let i = 0; i < doc.childCount; i += 1) {
    const child = doc.child(i)
    if (offsetPos === targetPos) {
      matchIndex = i
    }
    positions.push({ pos: offsetPos, node: child })
    offsetPos += child.nodeSize
  }
  if (matchIndex < 0) return null
  return { index: matchIndex, positions }
}

const GUTTER_COMPUTE_POSITION_CONFIG = {
  placement: 'left-start' as const,
  middleware: [
    offset({ mainAxis: 8, crossAxis: 2 }),
    {
      name: 'ensureGutterWidth',
      fn(state: {
        x: number
        y: number
        rects: { reference: { x: number }; floating: { width: number } }
      }) {
        const expectedWidth = 52
        if (state.rects.floating.width < expectedWidth) {
          return { x: state.rects.reference.x - expectedWidth - 8, y: state.y }
        }
        return { x: state.x, y: state.y }
      },
    },
  ],
}

export function BlockGutterHandle({
  editor,
  editable,
  spaceId = '',
  parentNodeId,
  compact = false,
  onTriggerUpload,
  onOpenLinkPicker,
  onTriggerMention,
}: BlockGutterHandleProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()

  const [hovered, setHovered] = useState<BlockCommandTarget | null>(null)
  const [inserterOpen, setInserterOpen] = useState(false)
  const [insertSide, setInsertSide] = useState<'below' | 'above'>('below')
  const [menuOpen, setMenuOpen] = useState(false)
  const [turnIntoOpen, setTurnIntoOpen] = useState(false)
  const [typingHidden, setTypingHidden] = useState(false)

  const lockedTargetRef = useRef<BlockCommandTarget | null>(null)
  const isLocked = inserterOpen || menuOpen
  const isLockedRef = useRef(isLocked)
  isLockedRef.current = isLocked

  const pointerDownPosRef = useRef<{ x: number; y: number } | null>(null)
  const draggedRef = useRef(false)

  const enabledSuites = siteConfig?.portal?.workspaceEnabledSuites
  const docSuiteEnabled = isSuiteEnabled('doc', enabledSuites)
  const defaultEmbedKind = useMemo<SuiteEmbedKind | null>(() => {
    const first = EMBEDDABLE_SUITES.find((s) => isSuiteEnabled(s.creationSuite, enabledSuites))
    return first ? first.embedKind : null
  }, [enabledSuites])

  const blockCommands = useMemo(
    () =>
      getBlockCommands({
        compact,
        docSuiteEnabled,
        defaultEmbedKind,
        hasSuiteEmbedNode: Boolean(editor?.schema.nodes.suiteEmbed),
        hasUploadHandler: Boolean(onTriggerUpload),
        hasLinkPickerHandler: Boolean(onOpenLinkPicker),
        hasMentionHandler: Boolean(onTriggerMention),
      }),
    [
      compact,
      docSuiteEnabled,
      defaultEmbedKind,
      editor,
      onTriggerUpload,
      onOpenLinkPicker,
      onTriggerMention,
    ],
  )

  const buildCommandContext = useCallback(
    (): BlockCommandContext => ({
      spaceId,
      parentNodeId,
      locale: i18n.language,
      t,
      queryClient,
      router,
      onTriggerUpload,
      onOpenLinkPicker,
      onTriggerMention,
    }),
    [
      spaceId,
      parentNodeId,
      i18n.language,
      t,
      queryClient,
      router,
      onTriggerUpload,
      onOpenLinkPicker,
      onTriggerMention,
    ],
  )

  // Lock TipTap DragHandle plugin while either popover is open so moving the pointer
  // toward the popover never jumps the handle to another block (metadata-only, 0 doc changes).
  useEffect(() => {
    if (!editor || editor.isDestroyed) return
    try {
      const tr = editor.state.tr
        .setMeta('lockDragHandle', isLocked)
        .setMeta('addToHistory', false)
      editor.view.dispatch(tr)
    } catch {
      // Editor view may not be mounted yet
    }
  }, [editor, isLocked])

  // Auto-hide the gutter smoothly when typing until pointer moves again
  useEffect(() => {
    if (!editor || editor.isDestroyed || !editable) return
    let dom: HTMLElement | null = null
    try {
      dom = editor.view.dom
    } catch {
      return
    }
    if (!dom) return

    const onKeyDown = (e: KeyboardEvent) => {
      if (isLockedRef.current) return
      if (e.key === 'Shift' || e.key === 'Control' || e.key === 'Alt' || e.key === 'Meta') return
      setTypingHidden(true)
    }
    const onPointerMove = () => {
      setTypingHidden((prev) => (prev ? false : prev))
    }

    dom.addEventListener('keydown', onKeyDown)
    window.addEventListener('pointermove', onPointerMove, { passive: true })
    return () => {
      dom?.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('pointermove', onPointerMove)
    }
  }, [editor, editable])

  const getActiveTarget = useCallback((): BlockCommandTarget | null => {
    return lockedTargetRef.current ?? hovered
  }, [hovered])

  const resolveActiveTarget = useCallback(
    (ed: Editor): { pos: number; node: PmNode } | null => {
      return resolveBlockTarget(ed, getActiveTarget())
    },
    [getActiveTarget],
  )

  const handleInserterOpenChange = useCallback(
    (open: boolean) => {
      if (open) {
        lockedTargetRef.current = lockedTargetRef.current ?? hovered
        setMenuOpen(false)
        setTurnIntoOpen(false)
        setTypingHidden(false)
      } else {
        lockedTargetRef.current = null
        setInsertSide('below')
      }
      setInserterOpen(open)
    },
    [hovered],
  )

  const handleMenuOpenChange = useCallback(
    (open: boolean) => {
      if (open) {
        if (draggedRef.current) {
          draggedRef.current = false
          return
        }
        lockedTargetRef.current = hovered
        setInserterOpen(false)
        setTypingHidden(false)
      } else {
        lockedTargetRef.current = null
        setTurnIntoOpen(false)
      }
      setMenuOpen(open)
    },
    [hovered],
  )

  const handleSelectBlock = useCallback(
    (item: BlockCommandItem) => {
      if (!editor || !editable) return
      const target = getActiveTarget()
      const side = insertSide
      setInserterOpen(false)
      lockedTargetRef.current = null
      setInsertSide('below')
      executeBlockCommand({
        editor,
        item,
        ctx: buildCommandContext(),
        target,
        insertSide: side,
      })
    },
    [editor, editable, getActiveTarget, insertSide, buildCommandContext],
  )

  const runOnTarget = useCallback(
    (action: (ed: Editor, resolved: { pos: number; node: PmNode }) => void) => {
      if (!editor || !editable) return
      const resolved = resolveActiveTarget(editor)
      if (!resolved) return
      action(editor, resolved)
      handleMenuOpenChange(false)
    },
    [editor, editable, resolveActiveTarget, handleMenuOpenChange],
  )

  const selectInsideBlock = (ed: Editor, resolved: { pos: number; node: PmNode }) => {
    const innerPos = Math.min(resolved.pos + 1, ed.state.doc.content.size)
    return ed.chain().focus().setTextSelection(innerPos)
  }

  const convertToColumns = (ed: Editor, resolved: { pos: number; node: PmNode }, cols: 2 | 3) => {
    const cloned = stripBlockIds(resolved.node.toJSON() as JSONContent)
    const firstColContent =
      resolved.node.type.name === 'columnList' ? [{ type: 'paragraph' }] : [cloned]
    const columns: JSONContent[] = [
      { type: 'column', content: firstColContent },
      ...Array.from({ length: cols - 1 }, () => ({
        type: 'column',
        content: [{ type: 'paragraph' }],
      })),
    ]
    ed.chain()
      .focus()
      .deleteRange({ from: resolved.pos, to: resolved.pos + resolved.node.nodeSize })
      .insertContentAt(resolved.pos, {
        type: 'columnList',
        attrs: { cols },
        content: columns,
      })
      .run()
  }

  const handleOpenInsertAbove = useCallback(() => {
    const active = getActiveTarget()
    setMenuOpen(false)
    setTurnIntoOpen(false)
    lockedTargetRef.current = active
    setInsertSide('above')
    setInserterOpen(true)
  }, [getActiveTarget])

  const handleMoveBlock = useCallback(
    (direction: 'up' | 'down') => {
      runOnTarget((ed, resolved) => {
        const info = findTopLevelBlockIndex(ed.state.doc, resolved.pos)
        if (!info) return
        const { index, positions } = info
        const swapIndex = direction === 'up' ? index - 1 : index + 1
        if (swapIndex < 0 || swapIndex >= positions.length) return

        const firstIdx = Math.min(index, swapIndex)
        const secondIdx = Math.max(index, swapIndex)
        const first = positions[firstIdx]!
        const second = positions[secondIdx]!

        const tr = ed.state.tr.replaceWith(first.pos, second.pos + second.node.nodeSize, [
          second.node,
          first.node,
        ])
        ed.view.dispatch(tr.scrollIntoView())
      })
    },
    [runOnTarget],
  )

  const handleDuplicate = useCallback(() => {
    runOnTarget((ed, resolved) => {
      const cloned = stripBlockIds(resolved.node.toJSON() as JSONContent)
      const insertPos = resolved.pos + resolved.node.nodeSize
      ed.chain().focus().insertContentAt(insertPos, cloned).run()
    })
  }, [runOnTarget])

  const handleCopyBlockLink = useCallback(() => {
    runOnTarget((ed, resolved) => {
      let blockId =
        typeof resolved.node.attrs?.blockId === 'string' ? resolved.node.attrs.blockId : ''
      if (!blockId) {
        blockId = generateFallbackBlockId()
        const tr = ed.state.tr.setNodeMarkup(resolved.pos, undefined, {
          ...resolved.node.attrs,
          blockId,
        })
        ed.view.dispatch(tr)
      }
      const url = `${window.location.origin}${window.location.pathname}${window.location.search}#block-${blockId}`
      void copyTextToClipboard(url)
      toast.success(t('cloudDocs.gutter.linkCopied'))
    })
  }, [runOnTarget, t])

  const handleDelete = useCallback(() => {
    runOnTarget((ed, resolved) => {
      ed.chain()
        .focus()
        .deleteRange({ from: resolved.pos, to: resolved.pos + resolved.node.nodeSize })
        .run()
    })
  }, [runOnTarget])

  if (!editor || !editable) return null

  const activeTarget = getActiveTarget()
  const activeNode = activeTarget?.node ?? null
  const isAtomTarget = Boolean(
    activeNode && (activeNode.isAtom || ATOM_NODE_TYPES.has(activeNode.type.name)),
  )

  const moveState = (() => {
    if (!activeTarget) return { canMoveUp: false, canMoveDown: false }
    const info = findTopLevelBlockIndex(editor.state.doc, activeTarget.pos)
    if (!info) return { canMoveUp: false, canMoveDown: false }
    return {
      canMoveUp: info.index > 0,
      canMoveDown: info.index < info.positions.length - 1,
    }
  })()

  const turnIntoItems: Array<{
    id: string
    label: string
    icon: typeof Pilcrow
    run: (ed: Editor, resolved: { pos: number; node: PmNode }) => void
  }> = [
    {
      id: 'paragraph',
      label: t('cloudDocs.bubble.paragraph'),
      icon: Pilcrow,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).setParagraph().run(),
    },
    {
      id: 'h1',
      label: t('cloudDocs.bubble.h1'),
      icon: Heading1,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).setHeading({ level: 1 }).run(),
    },
    {
      id: 'h2',
      label: t('cloudDocs.bubble.h2'),
      icon: Heading2,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).setHeading({ level: 2 }).run(),
    },
    {
      id: 'h3',
      label: t('cloudDocs.bubble.h3'),
      icon: Heading3,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).setHeading({ level: 3 }).run(),
    },
    {
      id: 'bulletList',
      label: t('cloudDocs.bubble.bulletList'),
      icon: List,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).toggleBulletList().run(),
    },
    {
      id: 'orderedList',
      label: t('cloudDocs.bubble.orderedList'),
      icon: ListOrdered,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).toggleOrderedList().run(),
    },
    {
      id: 'taskList',
      label: t('cloudDocs.bubble.taskList'),
      icon: CheckSquare,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).toggleTaskList().run(),
    },
    {
      id: 'blockquote',
      label: t('cloudDocs.bubble.blockquote'),
      icon: MessageSquareQuote,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).toggleBlockquote().run(),
    },
    {
      id: 'codeBlock',
      label: t('cloudDocs.bubble.codeBlock'),
      icon: Code2,
      run: (ed, resolved) => selectInsideBlock(ed, resolved).toggleCodeBlock().run(),
    },
    {
      id: 'callout',
      label: t('cloudDocs.bubble.callout'),
      icon: Sparkles,
      run: (ed, resolved) => {
        const text = resolved.node.textContent
        ed.chain()
          .focus()
          .deleteRange({ from: resolved.pos, to: resolved.pos + resolved.node.nodeSize })
          .insertContentAt(resolved.pos, {
            type: 'callout',
            attrs: { kind: 'note', title: '' },
            content: [
              {
                type: 'paragraph',
                content: text ? [{ type: 'text', text }] : [],
              },
            ],
          })
          .run()
      },
    },
    {
      id: 'columns2',
      label: t('cloudDocs.gutter.columns2'),
      icon: Columns2,
      run: (ed, resolved) => convertToColumns(ed, resolved, 2),
    },
    {
      id: 'columns3',
      label: t('cloudDocs.gutter.columns3'),
      icon: Columns3,
      run: (ed, resolved) => convertToColumns(ed, resolved, 3),
    },
  ]

  return (
    <DragHandle
      editor={editor}
      className={cn(
        'kanri-block-gutter',
        typingHidden && !isLocked && 'pointer-events-none opacity-0!',
      )}
      computePositionConfig={GUTTER_COMPUTE_POSITION_CONFIG}
      onElementDragStart={() => {
        draggedRef.current = true
        setMenuOpen(false)
        setInserterOpen(false)
      }}
      onElementDragEnd={() => {
        window.requestAnimationFrame(() => {
          draggedRef.current = false
        })
      }}
      onNodeChange={({ node, pos }) => {
        if (isLockedRef.current) return
        if (node && pos >= 0) {
          setHovered(toTarget(node, pos))
        } else {
          setHovered(null)
        }
      }}
    >
      <div
        className="flex shrink-0 items-center gap-0.5 select-none"
        data-testid="cloud-doc-block-gutter"
      >
        {/* [+] Zero-Mutation Block Inserter Popover */}
        <Popover open={inserterOpen} onOpenChange={handleInserterOpenChange}>
          <PopoverTrigger asChild>
            <button
              type="button"
              aria-label={t('cloudDocs.gutter.addBelow')}
              title={t('cloudDocs.gutter.addBlockTooltip')}
              data-testid="cloud-doc-gutter-plus-btn"
              onMouseDown={(e) => {
                // Keep editor focus intact and capture Alt+Click side before Popover opens
                e.preventDefault()
                e.stopPropagation()
                setInsertSide(e.altKey ? 'above' : 'below')
              }}
              className="kanri-block-gutter-btn flex size-6 items-center justify-center rounded-md text-muted-foreground/75 transition-colors hover:bg-muted hover:text-foreground"
            >
              <Plus className="size-3.5" />
            </button>
          </PopoverTrigger>

          <PopoverContent
            align="start"
            side="bottom"
            sideOffset={6}
            className="w-auto border-0 bg-transparent p-0 shadow-none"
            onOpenAutoFocus={(e) => {
              // BlockCommandMenu auto-focuses its own search input
              e.preventDefault()
            }}
          >
            <BlockCommandMenu
              items={blockCommands}
              onSelect={handleSelectBlock}
              onClose={() => {
                handleInserterOpenChange(false)
                editor.commands.focus()
              }}
            />
          </PopoverContent>
        </Popover>

        {/* [⋮⋮] Drag Handle & Block Action Menu */}
        <Popover open={menuOpen} onOpenChange={handleMenuOpenChange}>
          <PopoverTrigger asChild>
            <button
              type="button"
              aria-label={t('cloudDocs.gutter.dragOrMenu')}
              title={t('cloudDocs.gutter.dragOrMenu')}
              data-testid="cloud-doc-gutter-drag-btn"
              onPointerDown={(e) => {
                pointerDownPosRef.current = { x: e.clientX, y: e.clientY }
                draggedRef.current = false
              }}
              onClick={(e) => {
                const start = pointerDownPosRef.current
                pointerDownPosRef.current = null
                if (start) {
                  const dx = Math.abs(e.clientX - start.x)
                  const dy = Math.abs(e.clientY - start.y)
                  if (dx > 4 || dy > 4) {
                    draggedRef.current = true
                    e.preventDefault()
                    e.stopPropagation()
                  }
                }
              }}
              className="kanri-block-gutter-btn flex size-6 cursor-grab items-center justify-center rounded-md text-muted-foreground/75 transition-colors hover:bg-muted hover:text-foreground active:cursor-grabbing"
            >
              <GripVertical className="size-3.5" />
            </button>
          </PopoverTrigger>

          <PopoverContent
            align="start"
            side="bottom"
            sideOffset={6}
            className="w-56 border border-border bg-popover p-1.5 text-popover-foreground shadow-xl"
          >
            <div className="space-y-0.5 text-xs">
              {!isAtomTarget && (
                <>
                  <button
                    type="button"
                    onClick={() => setTurnIntoOpen((prev) => !prev)}
                    className={cn(
                      'flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left font-medium text-foreground transition-colors hover:bg-muted',
                      turnIntoOpen && 'bg-muted',
                    )}
                  >
                    <span>{t('cloudDocs.bubble.turnInto')}</span>
                    <ChevronRight
                      className={cn(
                        'size-3.5 text-muted-foreground transition-transform duration-150',
                        turnIntoOpen && 'rotate-90',
                      )}
                    />
                  </button>

                  {turnIntoOpen && (
                    <div className="my-1 max-h-60 space-y-0.5 overflow-y-auto rounded-lg bg-muted/60 p-1">
                      {turnIntoItems.map((item) => {
                        const Icon = item.icon
                        return (
                          <button
                            key={item.id}
                            type="button"
                            onClick={() => runOnTarget(item.run)}
                            className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs text-foreground transition-colors hover:bg-popover"
                          >
                            <Icon className="size-3.5 shrink-0 text-muted-foreground" />
                            <span className="truncate">{item.label}</span>
                          </button>
                        )
                      })}
                    </div>
                  )}
                </>
              )}

              <button
                type="button"
                onClick={handleOpenInsertAbove}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-foreground transition-colors hover:bg-muted"
              >
                <ArrowUpToLine className="size-3.5 text-muted-foreground" />
                <span>{t('cloudDocs.gutter.addAbove')}</span>
              </button>

              <button
                type="button"
                disabled={!moveState.canMoveUp}
                onClick={() => handleMoveBlock('up')}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-foreground transition-colors hover:bg-muted disabled:pointer-events-none disabled:opacity-40"
              >
                <ArrowUp className="size-3.5 text-muted-foreground" />
                <span>{t('cloudDocs.gutter.moveUp')}</span>
              </button>

              <button
                type="button"
                disabled={!moveState.canMoveDown}
                onClick={() => handleMoveBlock('down')}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-foreground transition-colors hover:bg-muted disabled:pointer-events-none disabled:opacity-40"
              >
                <ArrowDown className="size-3.5 text-muted-foreground" />
                <span>{t('cloudDocs.gutter.moveDown')}</span>
              </button>

              <div className="my-1 h-px bg-border" />

              <button
                type="button"
                onClick={handleDuplicate}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-foreground transition-colors hover:bg-muted"
              >
                <Copy className="size-3.5 text-muted-foreground" />
                <span>{t('cloudDocs.gutter.duplicate')}</span>
              </button>

              <button
                type="button"
                onClick={handleCopyBlockLink}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-foreground transition-colors hover:bg-muted"
              >
                <Link2 className="size-3.5 text-muted-foreground" />
                <span>{t('cloudDocs.gutter.copyLink')}</span>
              </button>

              <div className="my-1 h-px bg-border" />

              <button
                type="button"
                onClick={handleDelete}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-destructive transition-colors hover:bg-destructive/10"
              >
                <Trash2 className="size-3.5" />
                <span>{t('cloudDocs.blocks.deleteBlock')}</span>
              </button>
            </div>
          </PopoverContent>
        </Popover>
      </div>
    </DragHandle>
  )
}
