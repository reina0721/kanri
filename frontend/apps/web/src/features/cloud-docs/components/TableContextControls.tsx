'use client'

import type { Editor } from '@tiptap/react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

export function TableContextControls({ editor }: { editor: Editor | null }) {
  const { t } = useTranslation('kanri')
  const [inTable, setInTable] = useState(false)

  useEffect(() => {
    if (!editor) return
    const sync = () => setInTable(editor.isEditable && editor.isActive('table'))
    sync()
    editor.on('selectionUpdate', sync)
    editor.on('transaction', sync)
    return () => {
      editor.off('selectionUpdate', sync)
      editor.off('transaction', sync)
    }
  }, [editor])

  if (!editor || !inTable) return null

  return (
    <div
      className="sticky top-2 z-30 mx-auto mb-2 flex w-fit flex-wrap items-center gap-1 rounded-xl border border-border/80 bg-popover/95 px-2 py-1 text-[11px] shadow-md backdrop-blur-sm"
      data-testid="cloud-doc-table-controls"
    >
      <TableBtn onClick={() => editor.chain().focus().addRowBefore().run()}>
        {t('cloudDocs.blocks.tableRowAbove')}
      </TableBtn>
      <TableBtn onClick={() => editor.chain().focus().addRowAfter().run()}>
        {t('cloudDocs.blocks.tableRowBelow')}
      </TableBtn>
      <TableBtn onClick={() => editor.chain().focus().addColumnBefore().run()}>
        {t('cloudDocs.blocks.tableColLeft')}
      </TableBtn>
      <TableBtn onClick={() => editor.chain().focus().addColumnAfter().run()}>
        {t('cloudDocs.blocks.tableColRight')}
      </TableBtn>
      <span className="mx-0.5 h-3.5 w-px bg-border" />
      <TableBtn onClick={() => editor.chain().focus().toggleHeaderRow().run()}>
        {t('cloudDocs.blocks.tableHeader')}
      </TableBtn>
      <TableBtn danger onClick={() => editor.chain().focus().deleteRow().run()}>
        {t('cloudDocs.blocks.tableDelRow')}
      </TableBtn>
      <TableBtn danger onClick={() => editor.chain().focus().deleteColumn().run()}>
        {t('cloudDocs.blocks.tableDelCol')}
      </TableBtn>
      <TableBtn danger onClick={() => editor.chain().focus().deleteTable().run()}>
        {t('cloudDocs.blocks.tableDel')}
      </TableBtn>
    </div>
  )
}

function TableBtn({
  onClick,
  danger = false,
  children,
}: {
  onClick: () => void
  danger?: boolean
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
      className={`rounded-md px-2 py-1 font-medium transition-colors ${
        danger
          ? 'text-muted-foreground hover:bg-destructive/10 hover:text-destructive'
          : 'text-foreground/85 hover:bg-muted hover:text-foreground'
      }`}
    >
      {children}
    </button>
  )
}
