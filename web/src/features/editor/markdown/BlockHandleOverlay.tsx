import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { Editor } from '@tiptap/react'
import {
  ArrowDown,
  ArrowUp,
  Copy,
  GripVertical,
  Heading1,
  Heading2,
  List,
  Plus,
  Quote,
  Trash2,
  Type,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface BlockHandleOverlayProps {
  editor: Editor | null
  canvasRef: React.RefObject<HTMLDivElement | null>
  onOpenSlashAtBlock: (info: { from: number; to: number; top: number; left: number }) => void
}

interface ActiveBlockInfo {
  index: number
  pos: number
  nodeSize: number
  top: number
  height: number
}

function resolveTopLevelBlocks(editor: Editor): Array<{ index: number; pos: number; nodeSize: number }> {
  const blocks: Array<{ index: number; pos: number; nodeSize: number }> = []
  let offset = 0
  editor.state.doc.forEach((child, pos, index) => {
    blocks.push({ index, pos, nodeSize: child.nodeSize })
    offset += child.nodeSize
  })
  void offset
  return blocks
}

export function BlockHandleOverlay({
  editor,
  canvasRef,
  onOpenSlashAtBlock,
}: BlockHandleOverlayProps) {
  const { t } = useTranslation('editor')
  const [hoveredBlock, setHoveredBlock] = useState<ActiveBlockInfo | null>(null)
  const [draggingIndex, setDraggingIndex] = useState<number | null>(null)
  const [dropIndicatorTop, setDropIndicatorTop] = useState<number | null>(null)
  const [menuOpen, setMenuOpen] = useState(false)
  const dropTargetIndexRef = useRef<number | null>(null)

  const measureBlockAtIndex = useCallback(
    (index: number): ActiveBlockInfo | null => {
      if (!editor || !canvasRef.current) return null
      const blocks = resolveTopLevelBlocks(editor)
      const target = blocks[index]
      if (!target) return null
      const domNode = editor.view.nodeDOM(target.pos)
      if (!(domNode instanceof HTMLElement)) return null
      const canvasRect = canvasRef.current.getBoundingClientRect()
      const rect = domNode.getBoundingClientRect()
      return {
        index,
        pos: target.pos,
        nodeSize: target.nodeSize,
        top: rect.top - canvasRect.top,
        height: rect.height,
      }
    },
    [editor, canvasRef],
  )

  useEffect(() => {
    if (!editor || !canvasRef.current) return
    const canvas = canvasRef.current

    const handleMouseMove = (e: MouseEvent) => {
      if (draggingIndex !== null || menuOpen) return
      const blocks = resolveTopLevelBlocks(editor)
      const canvasRect = canvas.getBoundingClientRect()
      const relY = e.clientY - canvasRect.top
      for (const blk of blocks) {
        const domNode = editor.view.nodeDOM(blk.pos)
        if (!(domNode instanceof HTMLElement)) continue
        const r = domNode.getBoundingClientRect()
        const top = r.top - canvasRect.top
        if (relY >= top - 4 && relY <= top + r.height + 4) {
          setHoveredBlock({
            index: blk.index,
            pos: blk.pos,
            nodeSize: blk.nodeSize,
            top,
            height: r.height,
          })
          return
        }
      }
    }

    const handleSelectionUpdate = () => {
      if (menuOpen) return
      const { $from } = editor.state.selection
      if ($from.depth >= 1) {
        const idx = $from.index(0)
        const measured = measureBlockAtIndex(idx)
        if (measured) setHoveredBlock(measured)
      }
    }

    canvas.addEventListener('mousemove', handleMouseMove)
    editor.on('selectionUpdate', handleSelectionUpdate)
    return () => {
      canvas.removeEventListener('mousemove', handleMouseMove)
      editor.off('selectionUpdate', handleSelectionUpdate)
    }
  }, [editor, canvasRef, draggingIndex, menuOpen, measureBlockAtIndex])

  const moveBlock = useCallback(
    (fromIdx: number, toIdx: number) => {
      if (!editor || fromIdx === toIdx) return
      const blocks = resolveTopLevelBlocks(editor)
      if (fromIdx < 0 || fromIdx >= blocks.length || toIdx < 0 || toIdx >= blocks.length) return
      const src = blocks[fromIdx]!
      const nodeJson = editor.state.doc.child(fromIdx).toJSON()
      const tr = editor.state.tr
      const mappedNode = editor.state.schema.nodeFromJSON(nodeJson)
      tr.delete(src.pos, src.pos + src.nodeSize)
      // Recompute target insertion offset after deletion
      const afterDoc = tr.doc
      let insertPos = 0
      const clampedTarget = Math.min(toIdx, afterDoc.childCount)
      for (let i = 0; i < clampedTarget; i++) {
        insertPos += afterDoc.child(i).nodeSize
      }
      tr.insert(insertPos, mappedNode)
      editor.view.dispatch(tr)
      editor.commands.focus()
    },
    [editor],
  )

  // Deterministic pointer-drag reorder with cancel/blur safety
  useEffect(() => {
    if (draggingIndex === null || !editor || !canvasRef.current) return
    const canvas = canvasRef.current

    const resetDrag = () => {
      setDraggingIndex(null)
      setDropIndicatorTop(null)
      dropTargetIndexRef.current = null
    }

    const onPointerMove = (e: PointerEvent) => {
      const blocks = resolveTopLevelBlocks(editor)
      const canvasRect = canvas.getBoundingClientRect()
      const relY = e.clientY - canvasRect.top
      let bestIdx = blocks.length - 1
      let bestTop = 0
      for (const blk of blocks) {
        const domNode = editor.view.nodeDOM(blk.pos)
        if (!(domNode instanceof HTMLElement)) continue
        const r = domNode.getBoundingClientRect()
        const top = r.top - canvasRect.top
        const mid = top + r.height / 2
        if (relY < mid) {
          bestIdx = blk.index
          bestTop = top - 2
          break
        }
        bestIdx = blk.index
        bestTop = top + r.height + 2
      }
      dropTargetIndexRef.current = bestIdx
      setDropIndicatorTop(bestTop)
    }

    const onPointerUp = () => {
      const target = dropTargetIndexRef.current
      if (target !== null && target !== draggingIndex) {
        moveBlock(draggingIndex, target)
      }
      resetDrag()
    }

    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', onPointerUp)
    window.addEventListener('pointercancel', resetDrag)
    window.addEventListener('blur', resetDrag)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', onPointerUp)
      window.removeEventListener('pointercancel', resetDrag)
      window.removeEventListener('blur', resetDrag)
    }
  }, [draggingIndex, editor, canvasRef, moveBlock])

  if (!editor) return null

  const handleInsertBelow = () => {
    if (!hoveredBlock) return
    const insertAt = hoveredBlock.pos + hoveredBlock.nodeSize
    editor.chain().focus().insertContentAt(insertAt, { type: 'paragraph' }).setTextSelection(insertAt + 1).run()
    let top = hoveredBlock.top + hoveredBlock.height + 8
    let left = 44
    try {
      const coords = editor.view.coordsAtPos(insertAt + 1)
      const canvasRect = canvasRef.current?.getBoundingClientRect()
      if (canvasRect) {
        top = coords.bottom - canvasRect.top + 6
        left = Math.max(8, coords.left - canvasRect.left)
      }
    } catch {
      // Fallback to block rect coordinates in jsdom / detached view
    }
    onOpenSlashAtBlock({
      from: insertAt + 1,
      to: insertAt + 1,
      top,
      left,
    })
  }

  const handleDuplicate = () => {
    if (!hoveredBlock) return
    const nodeJson = editor.state.doc.child(hoveredBlock.index).toJSON()
    editor.chain().focus().insertContentAt(hoveredBlock.pos + hoveredBlock.nodeSize, nodeJson).run()
  }

  const handleDelete = () => {
    if (!hoveredBlock) return
    editor
      .chain()
      .focus()
      .deleteRange({ from: hoveredBlock.pos, to: hoveredBlock.pos + hoveredBlock.nodeSize })
      .run()
  }

  const handleTurnInto = (kind: 'paragraph' | 'h1' | 'h2' | 'bullet' | 'quote') => {
    if (!hoveredBlock) return
    editor.chain().focus().setTextSelection(hoveredBlock.pos + 1).run()
    if (kind === 'paragraph') editor.chain().focus().setParagraph().run()
    else if (kind === 'h1') editor.chain().focus().setHeading({ level: 1 }).run()
    else if (kind === 'h2') editor.chain().focus().setHeading({ level: 2 }).run()
    else if (kind === 'bullet') editor.chain().focus().toggleBulletList().run()
    else if (kind === 'quote') editor.chain().focus().toggleBlockquote().run()
  }

  const totalBlocks = editor.state.doc.childCount

  return (
    <>
      {hoveredBlock && (
        <div
          style={{ transform: `translate3d(0, ${Math.max(0, hoveredBlock.top + 2)}px, 0)` }}
          className="wysiwyg-block-handle pointer-events-auto absolute left-0.5 top-0 z-20 hidden items-center gap-0.5 sm:flex"
          data-testid="wysiwyg-block-handle"
        >
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={handleInsertBelow}
            title={t('blockHandle.insertBelow')}
            aria-label={t('blockHandle.insertBelow')}
            className="flex size-5 items-center justify-center rounded text-muted-foreground/75 transition-colors hover:bg-muted hover:text-foreground"
            data-testid="wysiwyg-block-add-btn"
          >
            <Plus className="size-3.5" />
          </button>

          <DropdownMenu modal={false} open={menuOpen} onOpenChange={setMenuOpen}>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                onPointerDown={(e) => {
                  if (e.button !== 0) return
                  // Start drag if user moves pointer while holding
                  const startY = e.clientY
                  const onMoveStart = (mv: PointerEvent) => {
                    if (Math.abs(mv.clientY - startY) > 6) {
                      window.removeEventListener('pointermove', onMoveStart)
                      window.removeEventListener('pointerup', onUpCancel)
                      setDraggingIndex(hoveredBlock.index)
                    }
                  }
                  const onUpCancel = () => {
                    window.removeEventListener('pointermove', onMoveStart)
                    window.removeEventListener('pointerup', onUpCancel)
                  }
                  window.addEventListener('pointermove', onMoveStart)
                  window.addEventListener('pointerup', onUpCancel)
                }}
                title={t('blockHandle.dragOrMenu')}
                aria-label={t('blockHandle.dragOrMenu')}
                className="flex size-5 cursor-grab items-center justify-center rounded text-muted-foreground/75 transition-colors hover:bg-muted hover:text-foreground active:cursor-grabbing"
                data-testid="wysiwyg-block-menu-btn"
              >
                <GripVertical className="size-3.5" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-44">
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={() => handleTurnInto('paragraph')}>
                <Type className="size-3.5" />
                <span>{t('wysiwygSlash.paragraph')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={() => handleTurnInto('h1')}>
                <Heading1 className="size-3.5" />
                <span>{t('slash.h1Label')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={() => handleTurnInto('h2')}>
                <Heading2 className="size-3.5" />
                <span>{t('slash.h2Label')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={() => handleTurnInto('bullet')}>
                <List className="size-3.5" />
                <span>{t('slash.bulletLabel')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={() => handleTurnInto('quote')}>
                <Quote className="size-3.5" />
                <span>{t('slash.quoteLabel')}</span>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                className="cursor-pointer gap-2 text-xs"
                disabled={hoveredBlock.index <= 0}
                onClick={() => moveBlock(hoveredBlock.index, hoveredBlock.index - 1)}
              >
                <ArrowUp className="size-3.5" />
                <span>{t('blockHandle.moveUp')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem
                className="cursor-pointer gap-2 text-xs"
                disabled={hoveredBlock.index >= totalBlocks - 1}
                onClick={() => moveBlock(hoveredBlock.index, hoveredBlock.index + 1)}
              >
                <ArrowDown className="size-3.5" />
                <span>{t('blockHandle.moveDown')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onClick={handleDuplicate}>
                <Copy className="size-3.5" />
                <span>{t('blockHandle.duplicate')}</span>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                className="cursor-pointer gap-2 text-xs text-destructive focus:text-destructive"
                onClick={handleDelete}
              >
                <Trash2 className="size-3.5" />
                <span>{t('blockHandle.delete')}</span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      )}

      {dropIndicatorTop !== null && (
        <div
          style={{ transform: `translate3d(0, ${dropIndicatorTop}px, 0)` }}
          className="pointer-events-none absolute inset-x-0 top-0 z-30 h-0.5 rounded-full bg-primary"
          aria-hidden="true"
        />
      )}
    </>
  )
}
