import type { Editor } from '@tiptap/react'
import {
  Columns3,
  Plus,
  Rows3,
  TableProperties,
  Trash2,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface TableContextControlsProps {
  editor: Editor | null
  canvasRef: React.RefObject<HTMLDivElement | null>
}

interface TableRect {
  top: number
  left: number
  width: number
  height: number
  canvasWidth: number
}

export function TableContextControls({ editor, canvasRef }: TableContextControlsProps) {
  const { t } = useTranslation('editor')
  const [rect, setRect] = useState<TableRect | null>(null)

  useEffect(() => {
    if (!editor) return
    let observedTable: HTMLTableElement | null = null
    let ro: ResizeObserver | null = null

    const computeRect = (table: HTMLTableElement) => {
      const cRect = canvasRef.current?.getBoundingClientRect()
      if (!cRect) return
      const tRect = table.getBoundingClientRect()
      const wrapper = table.closest('.tableWrapper') as HTMLElement | null
      const wRect = wrapper?.getBoundingClientRect()
      const left = Math.max(0, (wRect ? wRect.left : tRect.left) - cRect.left)
      const rawWidth = wRect ? wRect.width : tRect.width
      setRect({
        top: tRect.top - cRect.top,
        left,
        width: Math.max(0, Math.min(rawWidth, cRect.width - left)),
        height: tRect.height,
        canvasWidth: cRect.width,
      })
    }

    const update = () => {
      if (!editor.isActive('table') || !canvasRef.current) {
        setRect(null)
        return
      }
      try {
        const domAtPos = editor.view.domAtPos(editor.state.selection.from)
        const el =
          domAtPos.node instanceof HTMLElement ? domAtPos.node : domAtPos.node.parentElement
        const table = el?.closest('table')
        if (!table) {
          setRect(null)
          return
        }
        if (observedTable !== table) {
          ro?.disconnect()
          observedTable = table
          if (typeof ResizeObserver !== 'undefined') {
            ro = new ResizeObserver(() => computeRect(table))
            ro.observe(table)
          }
        }
        computeRect(table)
      } catch {
        setRect(null)
      }
    }

    update()
    const scrollContainer = document.getElementById('scroll-container')
    editor.on('selectionUpdate', update)
    editor.on('update', update)
    window.addEventListener('resize', update)
    scrollContainer?.addEventListener('scroll', update, { passive: true })
    return () => {
      ro?.disconnect()
      editor.off('selectionUpdate', update)
      editor.off('update', update)
      window.removeEventListener('resize', update)
      scrollContainer?.removeEventListener('scroll', update)
    }
  }, [editor, canvasRef])

  if (!editor || !rect) return null

  const toolbarMaxWidth = Math.max(220, rect.canvasWidth - rect.left - 8)
  const rightStripLeft = Math.min(rect.left + rect.width + 4, Math.max(0, rect.canvasWidth - 22))

  return (
    <>
      {/* Floating micro-toolbar anchored cleanly in the reserved breathing margin above the active table */}
      <div
        style={{
          top: Math.max(0, rect.top - 40),
          left: Math.max(0, rect.left),
          maxWidth: toolbarMaxWidth,
        }}
        className="absolute z-30 flex flex-wrap items-center gap-0.5 rounded-lg border border-border bg-popover/95 px-1.5 py-1 text-xs shadow-md backdrop-blur-sm"
        data-testid="wysiwyg-table-toolbar"
      >
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().addRowBefore().run()}
          className="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
          title={t('tableControls.addRowAbove')}
        >
          <Rows3 className="size-3" />
          <span>{t('tableControls.rowAbove')}</span>
        </button>
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().addRowAfter().run()}
          className="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
          title={t('tableControls.addRowBelow')}
        >
          <Plus className="size-3" />
          <span>{t('tableControls.rowBelow')}</span>
        </button>
        <span className="mx-0.5 h-3.5 w-px bg-border" />
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().addColumnBefore().run()}
          className="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
          title={t('tableControls.addColLeft')}
        >
          <Columns3 className="size-3" />
          <span>{t('tableControls.colLeft')}</span>
        </button>
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().addColumnAfter().run()}
          className="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
          title={t('tableControls.addColRight')}
        >
          <Plus className="size-3" />
          <span>{t('tableControls.colRight')}</span>
        </button>
        <span className="mx-0.5 h-3.5 w-px bg-border" />
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().toggleHeaderRow().run()}
          className="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
          title={t('tableControls.toggleHeader')}
        >
          <TableProperties className="size-3" />
          <span className="hidden sm:inline">{t('tableControls.headerRow')}</span>
        </button>
        <span className="mx-0.5 h-3.5 w-px bg-border" />
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().deleteRow().run()}
          className="inline-flex h-6 items-center rounded px-1.5 text-[11px] text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
          title={t('tableControls.deleteRow')}
        >
          {t('tableControls.delRow')}
        </button>
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().deleteColumn().run()}
          className="inline-flex h-6 items-center rounded px-1.5 text-[11px] text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
          title={t('tableControls.deleteCol')}
        >
          {t('tableControls.delCol')}
        </button>
        <button
          type="button"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => editor.chain().focus().deleteTable().run()}
          className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
          title={t('wysiwyg.deleteTable')}
          aria-label={t('wysiwyg.deleteTable')}
        >
          <Trash2 className="size-3" />
        </button>
      </div>

      {/* Subtle bottom-edge "+ Add row" bar seated in reserved table bottom margin */}
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        style={{
          top: rect.top + rect.height + 6,
          left: rect.left,
          width: rect.width,
        }}
        onClick={() => editor.chain().focus().addRowAfter().run()}
        className="absolute z-20 flex h-6 items-center justify-center gap-1 rounded-md border border-dashed border-border/70 bg-muted/30 text-[11px] font-medium text-muted-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary"
        data-testid="wysiwyg-table-edge-add-row"
      >
        <Plus className="size-3" />
        <span>{t('wysiwyg.addRow')}</span>
      </button>

      {/* Subtle right-edge "+ Add column" strip clamped inside canvas right edge */}
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        style={{
          top: rect.top,
          left: rightStripLeft,
          height: rect.height,
        }}
        onClick={() => editor.chain().focus().addColumnAfter().run()}
        title={t('wysiwyg.addColumn')}
        aria-label={t('wysiwyg.addColumn')}
        className="absolute z-20 flex w-5 items-center justify-center rounded-md border border-dashed border-border/70 bg-muted/30 text-muted-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary"
        data-testid="wysiwyg-table-edge-add-col"
      >
        <Plus className="size-3" />
      </button>
    </>
  )
}
