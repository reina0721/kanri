'use client'

import React, { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckSquare,
  ChevronDown,
  ChevronRight,
  CornerDownRight,
  FileText,
  Palette,
  Plus,
  Square,
  Trash2,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Textarea } from '@/components/ui/textarea'
import '../i18n'
import {
  MIND_COLORS,
  flattenVisibleNodeIds,
  type MindNode,
  type MindTodoState,
} from './types'

export interface MindOutlinePaneProps {
  root: MindNode
  selectedId: string
  focusRequestId: string | null
  readOnly?: boolean
  onSelect: (nodeId: string) => void
  onUpdateNode: (nodeId: string, patch: Partial<Omit<MindNode, 'id' | 'children'>>) => void
  onAddSibling: (targetId: string) => void
  onAddChild: (parentId: string) => void
  onIndent: (nodeId: string) => void
  onOutdent: (nodeId: string) => void
  onDelete: (nodeId: string) => void
  onClearFocusRequest: () => void
}

function nextTodoState(cur?: MindTodoState): MindTodoState {
  if (!cur || cur === 'none') return 'unchecked'
  if (cur === 'unchecked') return 'checked'
  return 'none'
}

export function MindOutlinePane({
  root,
  selectedId,
  focusRequestId,
  readOnly = false,
  onSelect,
  onUpdateNode,
  onAddSibling,
  onAddChild,
  onIndent,
  onOutdent,
  onDelete,
  onClearFocusRequest,
}: MindOutlinePaneProps) {
  const { t } = useTranslation('kanri')
  const [expandedNotes, setExpandedNotes] = useState<Record<string, boolean>>({})
  const inputRefs = useRef<Map<string, HTMLInputElement>>(new Map())
  const composingRef = useRef(false)
  const compositionEndedAtRef = useRef(0)

  useEffect(() => {
    if (!focusRequestId) return
    const el = inputRefs.current.get(focusRequestId)
    if (el) {
      el.focus()
      const len = el.value.length
      el.setSelectionRange(len, len)
      onClearFocusRequest()
    }
  }, [focusRequestId, onClearFocusRequest, root])

  const visibleOrder = flattenVisibleNodeIds(root)

  const focusOffsetNode = (nodeId: string, delta: -1 | 1) => {
    const idx = visibleOrder.indexOf(nodeId)
    const nextId = visibleOrder[idx + delta]
    if (!nextId) return
    onSelect(nextId)
    inputRefs.current.get(nextId)?.focus()
  }

  const renderNode = (node: MindNode, depth: number) => {
    const isRoot = depth === 0
    const isSelected = node.id === selectedId
    const hasChildren = node.children.length > 0
    const showNote = Boolean(expandedNotes[node.id] || (node.note && node.note.trim().length > 0))

    return (
      <div key={node.id} className="select-none">
        <div
          className={cn(
            'group flex items-start gap-1.5 rounded-lg px-2 py-1.5 transition-colors',
            isSelected ? 'bg-primary/8' : 'hover:bg-muted/40',
          )}
          style={{ paddingLeft: `${depth * 20 + 8}px` }}
          onClick={() => onSelect(node.id)}
        >
          {/* Collapse / Expand Chevron */}
          <button
            type="button"
            disabled={!hasChildren}
            onClick={(e) => {
              e.stopPropagation()
              if (hasChildren) {
                onUpdateNode(node.id, { collapsed: !node.collapsed })
              }
            }}
            className={cn(
              'mt-1 flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors',
              hasChildren
                ? 'hover:bg-muted hover:text-foreground cursor-pointer'
                : 'pointer-events-none opacity-25',
            )}
            aria-label={t('fbmMind.toggleCollapse')}
          >
            {hasChildren ? (
              node.collapsed ? (
                <ChevronRight className="size-3.5" />
              ) : (
                <ChevronDown className="size-3.5" />
              )
            ) : (
              <span
                className="size-1.5 rounded-full"
                style={{ backgroundColor: node.color || 'currentColor' }}
              />
            )}
          </button>

          {/* Optional Todo Checkbox */}
          {node.todo && node.todo !== 'none' && (
            <button
              type="button"
              disabled={readOnly}
              onClick={(e) => {
                e.stopPropagation()
                onUpdateNode(node.id, {
                  todo: node.todo === 'checked' ? 'unchecked' : 'checked',
                })
              }}
              className="mt-1 shrink-0 text-primary cursor-pointer"
              aria-label={t('fbmMind.toggleTodo')}
            >
              {node.todo === 'checked' ? (
                <CheckSquare className="size-4 text-emerald-600" />
              ) : (
                <Square className="size-4 text-muted-foreground" />
              )}
            </button>
          )}

          {/* Color Dot */}
          {node.color && (
            <span
              className="mt-2 size-2 shrink-0 rounded-full"
              style={{ backgroundColor: node.color }}
            />
          )}

          {/* Text Input + Optional Note */}
          <div className="min-w-0 flex-1 space-y-1">
            <input
              ref={(el) => {
                if (el) inputRefs.current.set(node.id, el)
                else inputRefs.current.delete(node.id)
              }}
              type="text"
              value={node.text}
              readOnly={readOnly}
              placeholder={t('fbmMind.nodePlaceholder')}
              onFocus={() => onSelect(node.id)}
              onChange={(e) => onUpdateNode(node.id, { text: e.target.value })}
              onCompositionStart={() => {
                composingRef.current = true
              }}
              onCompositionEnd={(e) => {
                composingRef.current = false
                compositionEndedAtRef.current = Date.now()
                if (!readOnly && e.currentTarget.value !== node.text) {
                  onUpdateNode(node.id, { text: e.currentTarget.value })
                }
              }}
              onKeyDown={(e) => {
                // Strict CJK IME composition protection
                const recentlyComposed = Date.now() - compositionEndedAtRef.current < 24
                if (
                  composingRef.current ||
                  e.nativeEvent.isComposing ||
                  e.keyCode === 229 ||
                  recentlyComposed
                ) {
                  return
                }

                if (e.key === 'ArrowUp') {
                  e.preventDefault()
                  focusOffsetNode(node.id, -1)
                  return
                }
                if (e.key === 'ArrowDown') {
                  e.preventDefault()
                  focusOffsetNode(node.id, 1)
                  return
                }
                if (readOnly) return

                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  if (isRoot) onAddChild(node.id)
                  else onAddSibling(node.id)
                } else if (e.key === 'Tab') {
                  e.preventDefault()
                  if (e.shiftKey) onOutdent(node.id)
                  else onIndent(node.id)
                } else if (e.key === 'Backspace' && !node.text && !isRoot && node.children.length === 0) {
                  e.preventDefault()
                  focusOffsetNode(node.id, -1)
                  onDelete(node.id)
                }
              }}
              className={cn(
                'w-full bg-transparent py-0.5 outline-none',
                isRoot
                  ? 'text-base font-bold text-foreground'
                  : depth === 1
                    ? 'text-sm font-semibold text-foreground'
                    : 'text-sm text-foreground/95',
                node.todo === 'checked' && 'line-through text-muted-foreground',
              )}
            />

            {showNote && (
              <Textarea
                value={node.note ?? ''}
                readOnly={readOnly}
                rows={2}
                placeholder={t('fbmMind.notePlaceholder')}
                onChange={(e) => onUpdateNode(node.id, { note: e.target.value })}
                className="min-h-[44px] resize-none bg-background/80 text-xs text-muted-foreground"
              />
            )}
          </div>

          {/* Hover / Selected Row Actions */}
          {!readOnly && (
            <div
              className={cn(
                'flex shrink-0 items-center gap-0.5 transition-opacity',
                isSelected ? 'opacity-100' : 'opacity-0 group-hover:opacity-100',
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
                onClick={() => onAddChild(node.id)}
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
                  onClick={() => onAddSibling(node.id)}
                >
                  <Plus className="size-3" />
                </Button>
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6"
                title={t('fbmMind.toggleTodo')}
                aria-label={t('fbmMind.toggleTodo')}
                onClick={() => onUpdateNode(node.id, { todo: nextTodoState(node.todo) })}
              >
                <CheckSquare className="size-3" />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6"
                title={t('fbmMind.toggleNote')}
                aria-label={t('fbmMind.toggleNote')}
                onClick={() =>
                  setExpandedNotes((prev) => ({ ...prev, [node.id]: !showNote }))
                }
              >
                <FileText className="size-3" />
              </Button>

              <Popover>
                <PopoverTrigger asChild>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="size-6"
                    title={t('fbmMind.colorLabel')}
                    aria-label={t('fbmMind.colorLabel')}
                  >
                    <Palette className="size-3" />
                  </Button>
                </PopoverTrigger>
                <PopoverContent align="end" className="w-auto p-2">
                  <div className="flex items-center gap-1.5">
                    {MIND_COLORS.map((c) => (
                      <button
                        key={c.id}
                        type="button"
                        onClick={() => onUpdateNode(node.id, { color: c.hex || undefined })}
                        className={cn(
                          'size-5 rounded-full border transition-transform hover:scale-110 cursor-pointer',
                          (node.color || '') === c.hex ? 'ring-2 ring-primary ring-offset-1' : '',
                        )}
                        style={{
                          backgroundColor: c.hex || 'transparent',
                        }}
                        aria-label={c.id}
                      />
                    ))}
                  </div>
                </PopoverContent>
              </Popover>

              {!isRoot && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-6 text-muted-foreground hover:text-destructive"
                  title={t('fbmMind.deleteNode')}
                  aria-label={t('fbmMind.deleteNode')}
                  onClick={() => onDelete(node.id)}
                >
                  <Trash2 className="size-3" />
                </Button>
              )}
            </div>
          )}
        </div>

        {/* Recursive Children */}
        {!node.collapsed && node.children.map((child) => renderNode(child, depth + 1))}
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col bg-background">
      <div className="border-b bg-muted/20 px-4 py-2 text-[11px] text-muted-foreground">
        {t('fbmMind.outlineHint')}
      </div>
      <div className="flex-1 overflow-y-auto p-3 sm:p-4">{renderNode(root, 0)}</div>
    </div>
  )
}
