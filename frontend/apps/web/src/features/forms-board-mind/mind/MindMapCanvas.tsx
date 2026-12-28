'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  MiniMap,
  Panel,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Edge,
  type Node,
  type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import dagre from '@dagrejs/dagre'
import {
  CheckSquare,
  CornerDownRight,
  Maximize,
  PanelRightOpen,
  Plus,
  Square,
  Trash2,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import '../i18n'
import type { MindLayout, MindNode } from './types'

export interface MindMapCanvasProps {
  root: MindNode
  layout: MindLayout
  selectedId: string
  readOnly?: boolean
  sidePeekEnabled?: boolean
  flushActiveEditRef?: React.MutableRefObject<(() => void) | null>
  onOpenLinkedDoc?: (spaceId: string, nodeId: string, title?: string) => void
  onSelect: (nodeId: string) => void
  onUpdateNode: (nodeId: string, patch: Partial<Omit<MindNode, 'id' | 'children'>>) => void
  onAddChild: (parentId: string) => void
  onAddSibling: (targetId: string) => void
  onDelete: (nodeId: string) => void
}

function extractMindNodeLinkedDoc(
  mindNode: MindNode,
): { spaceId: string; nodeId: string } | null {
  const hay = `${mindNode.note ?? ''}\n${mindNode.text ?? ''}`
  const match = hay.match(/\/s\/([^/\s?#]+)\/([^/\s?#)]+)/)
  if (!match || !match[1] || !match[2]) return null
  return {
    spaceId: decodeURIComponent(match[1]),
    nodeId: decodeURIComponent(match[2]),
  }
}

interface MindFlowNodeData extends Record<string, unknown> {
  mindNode: MindNode
  depth: number
  isSelected: boolean
  editingNodeId: string | null
  setEditingNodeId: (id: string | null) => void
  readOnly: boolean
  sidePeekEnabled: boolean
  side: 'center' | 'right' | 'left' | 'down'
  layout: MindLayout
  flushActiveEditRef?: React.MutableRefObject<(() => void) | null>
  onOpenLinkedDoc?: (spaceId: string, nodeId: string, title?: string) => void
  onSelect: (id: string) => void
  onUpdate: (id: string, patch: Partial<Omit<MindNode, 'id' | 'children'>>) => void
  onAddChild: (id: string) => void
  onAddSibling: (id: string) => void
  onDelete: (id: string) => void
}

type MindFlowNode = Node<MindFlowNodeData, 'mindNode'>

function MindFlowNodeCard({ data }: NodeProps<MindFlowNode>) {
  const { t } = useTranslation('kanri')
  const {
    mindNode,
    depth,
    isSelected,
    editingNodeId,
    setEditingNodeId,
    readOnly,
    sidePeekEnabled,
    side,
    layout,
    flushActiveEditRef,
    onOpenLinkedDoc,
    onSelect,
    onUpdate,
    onAddChild,
    onAddSibling,
    onDelete,
  } = data

  const linkedDoc = useMemo(() => extractMindNodeLinkedDoc(mindNode), [mindNode])

  const editing = editingNodeId === mindNode.id
  const setEditing = useCallback(
    (next: boolean) => {
      setEditingNodeId(next ? mindNode.id : null)
    },
    [mindNode.id, setEditingNodeId],
  )
  const [draft, setDraft] = useState(mindNode.text)
  const editingRef = useRef(editing)
  editingRef.current = editing
  const draftRef = useRef(draft)
  draftRef.current = draft
  const mindTextRef = useRef(mindNode.text)
  mindTextRef.current = mindNode.text
  const onUpdateRef = useRef(onUpdate)
  onUpdateRef.current = onUpdate
  const composingRef = useRef(false)
  const inputRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => {
    if (!editingRef.current) {
      draftRef.current = mindNode.text
      setDraft(mindNode.text)
    }
  }, [mindNode.text])

  useEffect(() => {
    if (editing) {
      inputRef.current?.focus()
      inputRef.current?.select()
    }
  }, [editing])

  const commitEdit = useCallback(() => {
    if (!editingRef.current) return
    editingRef.current = false
    setEditing(false)
    if (draftRef.current !== mindTextRef.current) {
      onUpdateRef.current(mindNode.id, { text: draftRef.current })
    }
  }, [mindNode.id, setEditing])

  useEffect(() => {
    if (!editing || !flushActiveEditRef) return
    flushActiveEditRef.current = commitEdit
    return () => {
      if (flushActiveEditRef.current === commitEdit) {
        flushActiveEditRef.current = null
      }
    }
  }, [editing, flushActiveEditRef, commitEdit])

  const isRoot = depth === 0
  const hasChildren = mindNode.children.length > 0
  const accentColor = mindNode.color || (isRoot ? '#3370ff' : undefined)

  const targetPos =
    layout === 'org'
      ? Position.Top
      : side === 'left'
        ? Position.Right
        : Position.Left
  const sourcePos =
    layout === 'org'
      ? Position.Bottom
      : side === 'left'
        ? Position.Left
        : Position.Right

  return (
    <div
      onClick={(e) => {
        e.stopPropagation()
        onSelect(mindNode.id)
      }}
      onDoubleClick={(e) => {
        e.stopPropagation()
        if (!readOnly) setEditing(true)
      }}
      className={cn(
        'group relative min-w-[140px] max-w-[260px] rounded-xl border bg-card px-3.5 py-2 text-left shadow-xs transition-all',
        isRoot && 'min-w-[170px] border-2 bg-primary/10 px-4 py-2.5 shadow-sm',
        isSelected && 'ring-2 ring-primary ring-offset-1 ring-offset-background',
      )}
      style={accentColor ? { borderColor: accentColor } : undefined}
    >
      {/* Handles */}
      {!isRoot && (
        <Handle
          type="target"
          position={targetPos}
          className="!size-2 !border-none !bg-muted-foreground/40"
        />
      )}
      {isRoot && layout === 'mindmap' ? (
        <>
          <Handle
            id="right"
            type="source"
            position={Position.Right}
            className="!size-2 !border-none !bg-primary/60"
          />
          <Handle
            id="left"
            type="source"
            position={Position.Left}
            className="!size-2 !border-none !bg-primary/60"
          />
        </>
      ) : (
        <Handle
          type="source"
          position={sourcePos}
          className="!size-2 !border-none !bg-muted-foreground/40"
        />
      )}

      {/* Node Body */}
      <div className="flex items-center gap-1.5">
        {mindNode.todo && mindNode.todo !== 'none' && (
          <button
            type="button"
            disabled={readOnly}
            onClick={(e) => {
              e.stopPropagation()
              onUpdate(mindNode.id, {
                todo: mindNode.todo === 'checked' ? 'unchecked' : 'checked',
              })
            }}
            className="shrink-0 cursor-pointer"
          >
            {mindNode.todo === 'checked' ? (
              <CheckSquare className="size-3.5 text-emerald-600" />
            ) : (
              <Square className="size-3.5 text-muted-foreground" />
            )}
          </button>
        )}

        {editing ? (
          <input
            ref={inputRef}
            value={draft}
            onChange={(e) => {
              draftRef.current = e.target.value
              setDraft(e.target.value)
            }}
            onBlur={commitEdit}
            onCompositionStart={() => {
              composingRef.current = true
            }}
            onCompositionEnd={(e) => {
              composingRef.current = false
              draftRef.current = e.currentTarget.value
              setDraft(e.currentTarget.value)
            }}
            onKeyDown={(e) => {
              e.stopPropagation()
              if (composingRef.current || e.nativeEvent.isComposing || e.keyCode === 229) {
                return
              }
              if (e.key === 'Enter') {
                e.preventDefault()
                commitEdit()
              } else if (e.key === 'Escape') {
                setDraft(mindNode.text)
                setEditing(false)
              }
            }}
            className="nodrag nopan w-full min-w-[100px] rounded bg-background px-1 py-0.5 text-xs font-medium outline-none ring-1 ring-primary"
          />
        ) : (
          <span
            className={cn(
              'min-w-0 flex-1 break-words leading-snug',
              isRoot ? 'text-sm font-bold text-foreground' : 'text-xs font-medium text-foreground',
              mindNode.todo === 'checked' && 'line-through text-muted-foreground',
            )}
          >
            {mindNode.text || t('fbmMind.nodePlaceholder')}
          </span>
        )}

        {/* Collapse badge */}
        {hasChildren && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              onUpdate(mindNode.id, { collapsed: !mindNode.collapsed })
            }}
            aria-label={t('fbmMind.toggleCollapse')}
            className="tabular-nums ml-1 flex size-5 shrink-0 items-center justify-center rounded-full border bg-muted/70 text-[10px] font-semibold text-muted-foreground hover:border-primary hover:text-primary cursor-pointer"
          >
            {mindNode.collapsed ? `+${mindNode.children.length}` : '−'}
          </button>
        )}
      </div>

      {mindNode.note?.trim() && (
        <p className="mt-1 line-clamp-2 border-t pt-1 text-[10px] text-muted-foreground">
          {mindNode.note}
        </p>
      )}

      {sidePeekEnabled && linkedDoc && onOpenLinkedDoc && !editing && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation()
            onOpenLinkedDoc(linkedDoc.spaceId, linkedDoc.nodeId, mindNode.text || undefined)
          }}
          className="mt-1.5 inline-flex items-center gap-1 rounded-md bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary hover:bg-primary/20 cursor-pointer"
          title={t('shell.sidePeek.openLinkedDoc', { defaultValue: 'Peek Linked Doc' })}
        >
          <PanelRightOpen className="size-3" />
          <span>{t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}</span>
        </button>
      )}

      {/* Quick Action Bar on Selected / Hover */}
      {!readOnly && !editing && (
        <div
          className={cn(
            'absolute -bottom-8 left-1/2 z-20 flex -translate-x-1/2 items-center gap-0.5 rounded-lg border bg-popover/95 p-0.5 shadow-md transition-opacity',
            isSelected ? 'opacity-100' : 'pointer-events-none opacity-0 group-hover:pointer-events-auto group-hover:opacity-100',
          )}
          onClick={(e) => e.stopPropagation()}
        >
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-6"
            title={t('fbmMind.addChild')}
            aria-label={t('fbmMind.addChild')}
            onClick={() => onAddChild(mindNode.id)}
          >
            <CornerDownRight className="size-3" />
          </Button>
          {!isRoot && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-6"
              title={t('fbmMind.addSibling')}
              aria-label={t('fbmMind.addSibling')}
              onClick={() => onAddSibling(mindNode.id)}
            >
              <Plus className="size-3" />
            </Button>
          )}
          {!isRoot && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-6 text-muted-foreground hover:text-destructive"
              title={t('fbmMind.deleteNode')}
              aria-label={t('fbmMind.deleteNode')}
              onClick={() => onDelete(mindNode.id)}
            >
              <Trash2 className="size-3" />
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

const NODE_TYPES = { mindNode: MindFlowNodeCard }

function measureNode(node: MindNode, depth: number): { width: number; height: number } {
  const len = Math.min(28, Math.max(8, (node.text || '').length))
  const width = Math.max(depth === 0 ? 180 : 150, len * 8 + 56)
  const height = node.note?.trim() ? 66 : depth === 0 ? 48 : 40
  return { width, height }
}

function layoutSubtreeWithDagre(
  subRoot: MindNode,
  rankdir: 'LR' | 'RL' | 'TB',
  baseDepth: number,
): Map<string, { x: number; y: number; width: number; height: number }> {
  const g = new dagre.graphlib.Graph()
  g.setDefaultEdgeLabel(() => ({}))
  g.setGraph({
    rankdir,
    nodesep: 26,
    ranksep: rankdir === 'TB' ? 58 : 72,
    marginx: 20,
    marginy: 20,
  })

  const walk = (n: MindNode, depth: number) => {
    const dims = measureNode(n, depth)
    g.setNode(n.id, dims)
    if (!n.collapsed) {
      for (const c of n.children) {
        g.setEdge(n.id, c.id)
        walk(c, depth + 1)
      }
    }
  }
  walk(subRoot, baseDepth)
  dagre.layout(g)

  const positions = new Map<string, { x: number; y: number; width: number; height: number }>()
  for (const id of g.nodes()) {
    const pos = g.node(id)
    if (pos) {
      positions.set(id, {
        x: pos.x - pos.width / 2,
        y: pos.y - pos.height / 2,
        width: pos.width,
        height: pos.height,
      })
    }
  }
  return positions
}

function buildGraphElements(
  root: MindNode,
  layout: MindLayout,
  selectedId: string,
  readOnly: boolean,
  sidePeekEnabled: boolean,
  callbacks: {
    editingNodeId: string | null
    setEditingNodeId: (id: string | null) => void
    flushActiveEditRef?: React.MutableRefObject<(() => void) | null>
    onOpenLinkedDoc?: (spaceId: string, nodeId: string, title?: string) => void
    onSelect: (id: string) => void
    onUpdate: (id: string, patch: Partial<Omit<MindNode, 'id' | 'children'>>) => void
    onAddChild: (id: string) => void
    onAddSibling: (id: string) => void
    onDelete: (id: string) => void
  },
): { nodes: MindFlowNode[]; edges: Edge[] } {
  const nodes: MindFlowNode[] = []
  const edges: Edge[] = []

  if (layout === 'mindmap') {
    const rightChildren: MindNode[] = []
    const leftChildren: MindNode[] = []
    if (!root.collapsed) {
      root.children.forEach((child, idx) => {
        if (idx % 2 === 0) rightChildren.push(child)
        else leftChildren.push(child)
      })
    }

    const rightDummy: MindNode = { ...root, children: rightChildren }
    const leftDummy: MindNode = { ...root, children: leftChildren }
    const rightPos = layoutSubtreeWithDagre(rightDummy, 'LR', 0)
    const leftPos = layoutSubtreeWithDagre(leftDummy, 'RL', 0)

    const rootRightAnchor = rightPos.get(root.id) ?? { x: 0, y: 0, width: 180, height: 48 }
    const rootLeftAnchor = leftPos.get(root.id) ?? { x: 0, y: 0, width: 180, height: 48 }
    const leftDx = rootRightAnchor.x - rootLeftAnchor.x
    const leftDy = rootRightAnchor.y - rootLeftAnchor.y

    nodes.push({
      id: root.id,
      type: 'mindNode',
      position: { x: rootRightAnchor.x, y: rootRightAnchor.y },
      data: {
        mindNode: root,
        depth: 0,
        isSelected: root.id === selectedId,
        readOnly,
        sidePeekEnabled,
        side: 'center',
        layout,
        ...callbacks,
      },
    })

    const appendBranch = (
      list: MindNode[],
      posMap: Map<string, { x: number; y: number }>,
      side: 'right' | 'left',
      dx: number,
      dy: number,
    ) => {
      const walk = (n: MindNode, parentId: string, depth: number) => {
        const pos = posMap.get(n.id) ?? { x: 0, y: 0 }
        nodes.push({
          id: n.id,
          type: 'mindNode',
          position: { x: pos.x + dx, y: pos.y + dy },
          data: {
            mindNode: n,
            depth,
            isSelected: n.id === selectedId,
            readOnly,
            sidePeekEnabled,
            side,
            layout,
            ...callbacks,
          },
        })
        edges.push({
          id: `${parentId}->${n.id}`,
          source: parentId,
          sourceHandle: parentId === root.id ? side : undefined,
          target: n.id,
          type: 'bezier',
          style: {
            stroke: n.color || '#94a3b8',
            strokeWidth: depth === 1 ? 2.2 : 1.6,
          },
        })
        if (!n.collapsed) {
          for (const child of n.children) {
            walk(child, n.id, depth + 1)
          }
        }
      }
      for (const branch of list) {
        walk(branch, root.id, 1)
      }
    }

    appendBranch(rightChildren, rightPos, 'right', 0, 0)
    appendBranch(leftChildren, leftPos, 'left', leftDx, leftDy)
    return { nodes, edges }
  }

  const rankdir = layout === 'org' ? 'TB' : 'LR'
  const positions = layoutSubtreeWithDagre(root, rankdir, 0)
  const walk = (n: MindNode, parentId: string | null, depth: number) => {
    const pos = positions.get(n.id) ?? { x: 0, y: 0 }
    nodes.push({
      id: n.id,
      type: 'mindNode',
      position: { x: pos.x, y: pos.y },
      data: {
        mindNode: n,
        depth,
        isSelected: n.id === selectedId,
        readOnly,
        sidePeekEnabled,
        side: layout === 'org' ? 'down' : 'right',
        layout,
        ...callbacks,
      },
    })
    if (parentId) {
      edges.push({
        id: `${parentId}->${n.id}`,
        source: parentId,
        target: n.id,
        type: layout === 'org' ? 'smoothstep' : 'bezier',
        style: {
          stroke: n.color || '#94a3b8',
          strokeWidth: depth === 1 ? 2.2 : 1.6,
        },
      })
    }
    if (!n.collapsed) {
      for (const c of n.children) {
        walk(c, n.id, depth + 1)
      }
    }
  }
  walk(root, null, 0)
  return { nodes, edges }
}

function MindMapInner(props: MindMapCanvasProps) {
  const { t } = useTranslation('kanri')
  const { fitView, zoomIn, zoomOut } = useReactFlow()
  const [editingNodeId, setEditingNodeId] = useState<string | null>(null)

  const callbacks = useMemo(
    () => ({
      editingNodeId,
      setEditingNodeId,
      flushActiveEditRef: props.flushActiveEditRef,
      onOpenLinkedDoc: props.onOpenLinkedDoc,
      onSelect: props.onSelect,
      onUpdate: props.onUpdateNode,
      onAddChild: props.onAddChild,
      onAddSibling: props.onAddSibling,
      onDelete: props.onDelete,
    }),
    [
      editingNodeId,
      props.flushActiveEditRef,
      props.onAddChild,
      props.onAddSibling,
      props.onDelete,
      props.onOpenLinkedDoc,
      props.onSelect,
      props.onUpdateNode,
    ],
  )

  const { nodes, edges } = useMemo(
    () =>
      buildGraphElements(
        props.root,
        props.layout,
        props.selectedId,
        Boolean(props.readOnly),
        Boolean(props.sidePeekEnabled),
        callbacks,
      ),
    [
      callbacks,
      props.layout,
      props.readOnly,
      props.root,
      props.selectedId,
      props.sidePeekEnabled,
    ],
  )

  const handleFitView = useCallback(() => {
    void fitView({ padding: 0.2, duration: 260 })
  }, [fitView])

  useEffect(() => {
    const timer = setTimeout(() => {
      void fitView({ padding: 0.22, duration: 220 })
    }, 60)
    return () => clearTimeout(timer)
  }, [fitView, props.layout])

  return (
    <div className="relative isolate h-full w-full bg-muted/15 [contain:layout_style]">
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={NODE_TYPES}
        fitView
        fitViewOptions={{ padding: 0.22 }}
        minZoom={0.25}
        maxZoom={2}
        nodesDraggable={false}
        nodesConnectable={false}
        zoomOnDoubleClick={false}
        onNodeDoubleClick={(_e, n) => {
          if (!props.readOnly) {
            props.onSelect(n.id)
            setEditingNodeId(n.id)
          }
        }}
        proOptions={{ hideAttribution: true }}
      >
        <Background variant={BackgroundVariant.Dots} gap={18} size={1} />
        <MiniMap
          pannable
          zoomable
          className="!rounded-xl !border !bg-card/90 !shadow-xs"
        />
        <Controls showInteractive={false} className="!rounded-lg !border !shadow-xs" />

        <Panel position="top-right" className="flex items-center gap-1 rounded-xl border bg-card/95 p-1 shadow-xs">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            title={t('fbmMind.zoomOut')}
            aria-label={t('fbmMind.zoomOut')}
            onClick={() => void zoomOut({ duration: 160 })}
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            title={t('fbmMind.zoomIn')}
            aria-label={t('fbmMind.zoomIn')}
            onClick={() => void zoomIn({ duration: 160 })}
          >
            <ZoomIn className="size-3.5" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            title={t('fbmMind.fitView')}
            aria-label={t('fbmMind.fitView')}
            onClick={handleFitView}
          >
            <Maximize className="size-3.5" />
          </Button>
        </Panel>

        <Panel
          position="bottom-left"
          className="rounded-lg border bg-card/90 px-2.5 py-1 text-[11px] text-muted-foreground shadow-2xs"
        >
          {t('fbmMind.doubleClickEdit')}
        </Panel>
      </ReactFlow>
    </div>
  )
}

export default function MindMapCanvas(props: MindMapCanvasProps) {
  return (
    <ReactFlowProvider>
      <MindMapInner {...props} />
    </ReactFlowProvider>
  )
}
