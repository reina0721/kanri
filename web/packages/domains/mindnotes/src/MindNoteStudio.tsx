import * as React from 'react'
import { Columns2, GitBranch, ListTree, Plus, Trash2 } from 'lucide-react'

export interface MindNoteNode {
  id: string
  text: string
  note?: string
  checked?: boolean
  collapsed?: boolean
  children: MindNoteNode[]
}

export type MindNoteViewMode = 'outline' | 'mindmap' | 'split'

export interface MindNoteStudioProps {
  root: MindNoteNode
  readOnly?: boolean
  onChange: (nextRoot: MindNoteNode) => void
  labels: {
    outline: string
    mindmap: string
    split: string
    addChild: string
    deleteNode: string
    placeholder: string
  }
}

function makeId(): string {
  return 'mn_' + Math.random().toString(36).slice(2, 10)
}

function updateNodeInTree(node: MindNoteNode, targetId: string, updater: (n: MindNoteNode) => MindNoteNode): MindNoteNode {
  if (node.id === targetId) return updater(node)
  return { ...node, children: node.children.map((c) => updateNodeInTree(c, targetId, updater)) }
}

function removeNodeInTree(node: MindNoteNode, targetId: string): MindNoteNode {
  return {
    ...node,
    children: node.children
      .filter((c) => c.id !== targetId)
      .map((c) => removeNodeInTree(c, targetId)),
  }
}

export function mindNoteToMarkdown(node: MindNoteNode, depth = 0): string {
  const indent = '  '.repeat(depth)
  const prefix = depth === 0 ? '# ' : `${indent}- `
  const lines = [`${prefix}${node.text}`]
  for (const child of node.children) {
    lines.push(mindNoteToMarkdown(child, depth + 1))
  }
  return lines.join('\n')
}

export function MindNoteStudio({ root, readOnly, onChange, labels }: MindNoteStudioProps) {
  const [mode, setMode] = React.useState<MindNoteViewMode>('split')
  const [selectedId, setSelectedId] = React.useState<string>(root.id)

  const handleRename = (id: string, text: string) => {
    onChange(updateNodeInTree(root, id, (n) => ({ ...n, text })))
  }

  const handleAddChild = (parentId: string) => {
    const child: MindNoteNode = { id: makeId(), text: '', children: [] }
    onChange(updateNodeInTree(root, parentId, (n) => ({ ...n, collapsed: false, children: [...n.children, child] })))
    setSelectedId(child.id)
  }

  const handleDelete = (id: string) => {
    if (id === root.id) return
    onChange(removeNodeInTree(root, id))
    setSelectedId(root.id)
  }

  const renderOutline = (node: MindNoteNode, depth = 0): React.ReactNode => {
    const selected = node.id === selectedId
    return (
      <div key={node.id} style={{ paddingLeft: depth === 0 ? 0 : 18 }} className="space-y-1">
        <div
          onClick={() => setSelectedId(node.id)}
          className={[
            'group flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 transition-colors',
            selected ? 'bg-[var(--accent)] text-[var(--accent-foreground)]' : 'hover:bg-[var(--secondary)]',
          ].join(' ')}
        >
          <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--primary)]" />
          <input
            type="text"
            value={node.text}
            readOnly={readOnly}
            placeholder={labels.placeholder}
            onChange={(e) => handleRename(node.id, e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return
              if (e.key === 'Tab' && !readOnly) {
                e.preventDefault()
                handleAddChild(node.id)
              }
            }}
            className="min-w-0 flex-1 bg-transparent text-sm font-medium focus:outline-none"
          />
          {!readOnly && (
            <div className="flex items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100">
              <button
                type="button"
                title={labels.addChild}
                aria-label={labels.addChild}
                onClick={(e) => {
                  e.stopPropagation()
                  handleAddChild(node.id)
                }}
                className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-lg hover:bg-[var(--card)]"
              >
                <Plus className="h-3.5 w-3.5" />
              </button>
              {node.id !== root.id && (
                <button
                  type="button"
                  title={labels.deleteNode}
                  aria-label={labels.deleteNode}
                  onClick={(e) => {
                    e.stopPropagation()
                    handleDelete(node.id)
                  }}
                  className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-lg text-[var(--destructive)] hover:bg-[var(--card)]"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              )}
            </div>
          )}
        </div>
        {!node.collapsed && node.children.map((c) => renderOutline(c, depth + 1))}
      </div>
    )
  }

  const renderMindMapNode = (node: MindNoteNode, depth = 0): React.ReactNode => {
    const selected = node.id === selectedId
    return (
      <div key={node.id} className="flex items-center gap-4">
        <div
          onClick={() => setSelectedId(node.id)}
          className={[
            'kanri-acrylic cursor-pointer rounded-2xl px-3.5 py-2 text-sm font-medium transition-all',
            depth === 0 ? 'bg-[var(--primary)] text-[var(--primary-foreground)]' : '',
            selected ? 'ring-2 ring-[var(--primary)]' : '',
          ].join(' ')}
        >
          {node.text || labels.placeholder}
        </div>
        {node.children.length > 0 && (
          <div className="flex flex-col gap-2.5 border-l-2 border-[var(--border)] pl-4">
            {node.children.map((c) => renderMindMapNode(c, depth + 1))}
          </div>
        )}
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col bg-[var(--background)]">
      <div className="kanri-acrylic flex items-center justify-between border-b border-[var(--border)] px-4 py-2">
        <div className="inline-flex items-center rounded-full bg-[var(--secondary)] p-0.5">
          {(
            [
              { id: 'outline', label: labels.outline, icon: <ListTree className="h-3.5 w-3.5" /> },
              { id: 'split', label: labels.split, icon: <Columns2 className="h-3.5 w-3.5" /> },
              { id: 'mindmap', label: labels.mindmap, icon: <GitBranch className="h-3.5 w-3.5" /> },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => setMode(tab.id)}
              className={[
                'kanri-tactile inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-full px-3 text-xs font-medium',
                mode === tab.id ? 'bg-[var(--card)] text-[var(--foreground)] shadow-sm' : 'text-[var(--muted-foreground)]',
              ].join(' ')}
            >
              {tab.icon}
              <span>{tab.label}</span>
            </button>
          ))}
        </div>
      </div>

      <div className="flex min-h-0 flex-1 overflow-hidden">
        {(mode === 'outline' || mode === 'split') && (
          <div className="min-w-0 flex-1 overflow-auto p-5 border-r border-[var(--border)]">
            {renderOutline(root)}
          </div>
        )}
        {(mode === 'mindmap' || mode === 'split') && (
          <div className="min-w-0 flex-1 overflow-auto p-6 bg-[var(--secondary)]/30">
            {renderMindMapNode(root)}
          </div>
        )}
      </div>
    </div>
  )
}
