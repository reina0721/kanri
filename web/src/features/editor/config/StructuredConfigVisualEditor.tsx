import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import { cn } from '@/lib/utils'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Eye,
  EyeOff,
  FileCode2,
  FolderPlus,
  Lock,
  Plus,
  Redo2,
  Search,
  Trash2,
  Undo2,
  X,
} from 'lucide-react'
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import type { StructuredConfigFormat } from '../editorCapabilities'
import type { VisualEditorHandle } from '../visualEditorTypes'
import {
  isSensitiveConfigKey,
  parseStructuredConfig,
  serializeStructuredConfig,
  type ConfigEntryNode,
  type ConfigValueType,
} from './configCodec'

export interface StructuredConfigVisualEditorProps {
  initialValue: string
  format: StructuredConfigFormat
  onChange: (nextText: string) => void
  onSwitchToSource?: () => void
}

const MAX_UNDO = 80

function updateNodeTree(
  nodes: ConfigEntryNode[],
  targetId: string,
  updater: (node: ConfigEntryNode) => ConfigEntryNode,
): ConfigEntryNode[] {
  return nodes.map((n) => {
    if (n.id === targetId) return updater(n)
    if (n.children) {
      return { ...n, children: updateNodeTree(n.children, targetId, updater) }
    }
    return n
  })
}

function removeNodeTree(nodes: ConfigEntryNode[], targetId: string): ConfigEntryNode[] {
  return nodes
    .filter((n) => n.id !== targetId)
    .map((n) => (n.children ? { ...n, children: removeNodeTree(n.children, targetId) } : n))
}

function appendChildToTree(
  nodes: ConfigEntryNode[],
  parentId: string,
  child: ConfigEntryNode,
): ConfigEntryNode[] {
  return nodes.map((n) => {
    if (n.id === parentId) {
      const existing = n.children ?? []
      const nextChild =
        n.type === 'array' ? { ...child, key: String(existing.length) } : child
      return { ...n, children: [...existing, nextChild] }
    }
    if (n.children) {
      return { ...n, children: appendChildToTree(n.children, parentId, child) }
    }
    return n
  })
}

function countLeafEntries(nodes: ConfigEntryNode[]): number {
  let count = 0
  for (const n of nodes) {
    if (n.children && (n.type === 'object' || n.type === 'array')) {
      count += countLeafEntries(n.children)
    } else {
      count += 1
    }
  }
  return count
}

function matchesSearch(node: ConfigEntryNode, q: string): boolean {
  if (!q) return true
  if (node.key.toLowerCase().includes(q)) return true
  if (node.value !== undefined && String(node.value).toLowerCase().includes(q)) return true
  if (node.comment && node.comment.toLowerCase().includes(q)) return true
  if (node.children) return node.children.some((c) => matchesSearch(c, q))
  return false
}

function collectContainerIds(nodes: ConfigEntryNode[]): string[] {
  const ids: string[] = []
  for (const n of nodes) {
    if (n.type === 'object' || n.type === 'array') {
      ids.push(n.id)
      if (n.children) ids.push(...collectContainerIds(n.children))
    }
  }
  return ids
}

const StructuredConfigVisualEditor = forwardRef<
  VisualEditorHandle,
  StructuredConfigVisualEditorProps
>(function StructuredConfigVisualEditor(
  { initialValue, format, onChange, onSwitchToSource },
  ref,
) {
  const { t } = useTranslation('editor')
  const parsed = useMemo(() => parseStructuredConfig(format, initialValue), [format, initialValue])
  const [nodes, setNodes] = useState<ConfigEntryNode[]>(parsed.nodes)
  const [searchQuery, setSearchQuery] = useState('')
  const [collapsedIds, setCollapsedIds] = useState<Set<string>>(() => new Set())
  const [revealedSecrets, setRevealedSecrets] = useState<Set<string>>(() => new Set())
  const [newKey, setNewKey] = useState('')
  const [newVal, setNewVal] = useState('')
  const [newSectionName, setNewSectionName] = useState('')
  const [addingSection, setAddingSection] = useState(false)

  const latestTextRef = useRef(initialValue)
  const undoStackRef = useRef<ConfigEntryNode[][]>([])
  const redoStackRef = useRef<ConfigEntryNode[][]>([])
  const [historyCounts, setHistoryCounts] = useState({ undo: 0, redo: 0 })
  const containerRef = useRef<HTMLDivElement | null>(null)

  const onChangeRef = useRef(onChange)
  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])

  const commit = useCallback(
    (updater: (prev: ConfigEntryNode[]) => ConfigEntryNode[]) => {
      setNodes((prev) => {
        undoStackRef.current = [...undoStackRef.current.slice(-(MAX_UNDO - 1)), prev]
        redoStackRef.current = []
        setHistoryCounts({ undo: undoStackRef.current.length, redo: 0 })
        const next = updater(prev)
        const serialized = serializeStructuredConfig(
          format,
          latestTextRef.current,
          next,
          parsed.rootKind ?? 'object',
        )
        latestTextRef.current = serialized
        onChangeRef.current(serialized)
        return next
      })
    },
    [format, parsed.rootKind],
  )

  const handleUndo = useCallback(() => {
    const snap = undoStackRef.current.pop()
    if (!snap) return
    setNodes((prev) => {
      redoStackRef.current.push(prev)
      setHistoryCounts({ undo: undoStackRef.current.length, redo: redoStackRef.current.length })
      const serialized = serializeStructuredConfig(
        format,
        latestTextRef.current,
        snap,
        parsed.rootKind ?? 'object',
      )
      latestTextRef.current = serialized
      onChangeRef.current(serialized)
      return snap
    })
  }, [format, parsed.rootKind])

  const handleRedo = useCallback(() => {
    const snap = redoStackRef.current.pop()
    if (!snap) return
    setNodes((prev) => {
      undoStackRef.current.push(prev)
      setHistoryCounts({ undo: undoStackRef.current.length, redo: redoStackRef.current.length })
      const serialized = serializeStructuredConfig(
        format,
        latestTextRef.current,
        snap,
        parsed.rootKind ?? 'object',
      )
      latestTextRef.current = serialized
      onChangeRef.current(serialized)
      return snap
    })
  }, [format, parsed.rootKind])

  useImperativeHandle(
    ref,
    () => ({
      focus: () => containerRef.current?.focus(),
      undo: handleUndo,
      redo: handleRedo,
      scrollToLine: (line: number) => {
        const el = containerRef.current?.querySelector(`[data-config-line="${line}"]`)
        if (el instanceof HTMLElement) {
          el.scrollIntoView({ behavior: 'smooth', block: 'center' })
        }
      },
    }),
    [handleUndo, handleRedo],
  )

  if (!parsed.ok) {
    return (
      <div
        className="space-y-3 rounded-xl border border-amber-500/35 bg-amber-500/10 p-6 text-center"
        data-testid="config-parse-error-card"
      >
        <AlertTriangle className="mx-auto size-6 text-amber-600 dark:text-amber-400" />
        <p className="text-sm font-medium text-foreground">
          {t('configEditor.syntaxErrorTitle', { format: format.toUpperCase() })}
        </p>
        <p className="font-mono text-xs text-muted-foreground">
          {parsed.errorLine ? `Line ${parsed.errorLine}: ` : ''}
          {parsed.error}
        </p>
        <p className="text-xs text-muted-foreground">{t('configEditor.syntaxErrorHint')}</p>
        {onSwitchToSource && (
          <Button size="sm" variant="secondary" className="gap-1.5" onClick={onSwitchToSource}>
            <FileCode2 className="size-3.5" />
            <span>{t('tabular.openInSource')}</span>
          </Button>
        )}
      </div>
    )
  }

  const q = searchQuery.trim().toLowerCase()
  const totalLeaves = countLeafEntries(nodes)

  const handleAddRootEntry = () => {
    const cleanKey = newKey.trim()
    if (!cleanKey && parsed.rootKind !== 'array') return
    if (
      parsed.rootKind !== 'array' &&
      nodes.some((n) => n.key === cleanKey)
    ) {
      return
    }
    const id = `new-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    commit((prev) => [
      ...prev,
      {
        id,
        key: parsed.rootKind === 'array' ? String(prev.length) : cleanKey,
        type: 'string',
        value: newVal,
        isSecret: isSensitiveConfigKey(cleanKey),
      },
    ])
    setNewKey('')
    setNewVal('')
  }

  const handleAddSection = () => {
    const clean = newSectionName.trim()
    if (!clean || nodes.some((n) => n.key === clean)) return
    const id = `sec-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    commit((prev) => [
      ...prev,
      {
        id,
        key: clean,
        type: 'object',
        children: [],
      },
    ])
    setNewSectionName('')
    setAddingSection(false)
  }

  const handleTypeChange = (node: ConfigEntryNode, nextType: ConfigValueType) => {
    commit((prev) =>
      updateNodeTree(prev, node.id, (n) => {
        if (nextType === 'boolean') return { ...n, type: 'boolean', value: Boolean(n.value), children: undefined }
        if (nextType === 'number') {
          const parsedNum = Number(n.value)
          return { ...n, type: 'number', value: Number.isFinite(parsedNum) ? parsedNum : 0, children: undefined }
        }
        if (nextType === 'null') return { ...n, type: 'null', value: null, children: undefined }
        if (nextType === 'object') return { ...n, type: 'object', value: undefined, children: n.children ?? [] }
        if (nextType === 'array') return { ...n, type: 'array', value: undefined, children: n.children ?? [] }
        return { ...n, type: 'string', value: n.value == null ? '' : String(n.value), children: undefined }
      }),
    )
  }

  const renderNode = (
    node: ConfigEntryNode,
    depth: number,
    siblings: ConfigEntryNode[],
    parentIsArray: boolean,
  ) => {
    if (!matchesSearch(node, q)) return null
    const isContainer = node.type === 'object' || node.type === 'array'
    const isCollapsed = collapsedIds.has(node.id)
    const isSecret = Boolean(node.isSecret)
    const secretVisible = revealedSecrets.has(node.id)

    const toggleCollapse = () => {
      setCollapsedIds((prev) => {
        const next = new Set(prev)
        if (next.has(node.id)) next.delete(node.id)
        else next.add(node.id)
        return next
      })
    }

    const handleRenameKey = (nextKey: string) => {
      const trimmed = nextKey.trim()
      if (!trimmed || trimmed === node.key) return
      if (!parentIsArray && siblings.some((s) => s.id !== node.id && s.key === trimmed)) {
        return
      }
      commit((prev) =>
        updateNodeTree(prev, node.id, (n) => ({
          ...n,
          key: trimmed,
          isSecret: isSensitiveConfigKey(trimmed),
        })),
      )
    }

    return (
      <div
        key={node.id}
        data-config-line={node.line}
        className={cn(
          'rounded-lg transition-colors',
          depth === 0 && isContainer && 'border border-border/60 bg-muted/15 p-2.5',
        )}
      >
        <div
          className={cn(
            'group/row flex flex-wrap items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-muted/35',
            node.duplicate && 'bg-amber-500/10',
          )}
          style={depth > 0 ? { paddingLeft: `${depth * 18 + 8}px` } : undefined}
        >
          {/* Expand/collapse button for objects & arrays */}
          {isContainer ? (
            <button
              type="button"
              onClick={toggleCollapse}
              className="flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
              aria-label={isCollapsed ? t('configEditor.expand') : t('configEditor.collapse')}
            >
              {isCollapsed ? (
                <ChevronRight className="size-3.5" />
              ) : (
                <ChevronDown className="size-3.5" />
              )}
            </button>
          ) : (
            <span className="size-5 shrink-0" />
          )}

          {/* Key field */}
          {parentIsArray ? (
            <span className="w-10 shrink-0 rounded bg-muted px-1.5 py-0.5 text-center font-mono text-[11px] tabular-nums text-muted-foreground">
              [{node.key}]
            </span>
          ) : (
            <input
              type="text"
              defaultValue={node.key}
              onBlur={(e) => handleRenameKey(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter') {
                  e.preventDefault()
                  ;(e.target as HTMLInputElement).blur()
                }
              }}
              className="w-40 shrink-0 rounded border border-transparent bg-transparent px-1.5 py-0.5 font-mono text-xs font-medium text-foreground hover:border-border/70 focus:border-primary focus:bg-background focus:outline-none sm:w-48"
              data-testid={`config-key-${node.key}`}
            />
          )}

          {/* Value control by type */}
          <div className="flex min-w-[180px] flex-1 items-center gap-1.5">
            {node.type === 'protected' ? (
              <span
                className="inline-flex items-center gap-1.5 rounded-md border border-border/60 bg-muted/60 px-2 py-1 font-mono text-xs text-muted-foreground"
                title={t('configEditor.protectedHint')}
              >
                <Lock className="size-3 shrink-0 text-amber-600 dark:text-amber-400" />
                <span className="max-w-[260px] truncate">{node.raw}</span>
              </span>
            ) : node.type === 'boolean' ? (
              <div className="flex items-center gap-2">
                <Switch
                  checked={Boolean(node.value)}
                  onCheckedChange={(checked) =>
                    commit((prev) =>
                      updateNodeTree(prev, node.id, (n) => ({ ...n, value: checked })),
                    )
                  }
                  data-testid={`config-switch-${node.key}`}
                />
                <span className="font-mono text-xs text-muted-foreground">
                  {node.value ? 'true' : 'false'}
                </span>
              </div>
            ) : node.type === 'number' ? (
              <Input
                type="number"
                value={node.value == null ? '' : String(node.value)}
                onChange={(e) => {
                  const num = Number(e.target.value)
                  commit((prev) =>
                    updateNodeTree(prev, node.id, (n) => ({
                      ...n,
                      value: Number.isFinite(num) ? num : 0,
                    })),
                  )
                }}
                className="h-7 max-w-[180px] bg-background font-mono text-xs tabular-nums"
                data-testid={`config-value-${node.key}`}
              />
            ) : node.type === 'null' ? (
              <span className="rounded bg-muted px-2 py-0.5 font-mono text-xs text-muted-foreground">
                null
              </span>
            ) : isContainer ? (
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {node.type === 'array'
                  ? t('configEditor.arrayCount', { count: node.children?.length ?? 0 })
                  : t('configEditor.objectCount', { count: node.children?.length ?? 0 })}
              </span>
            ) : (
              <div className="relative flex flex-1 items-center gap-1">
                <Input
                  type={isSecret && !secretVisible ? 'password' : 'text'}
                  value={String(node.value ?? '')}
                  onChange={(e) =>
                    commit((prev) =>
                      updateNodeTree(prev, node.id, (n) => ({ ...n, value: e.target.value })),
                    )
                  }
                  className="h-7 flex-1 bg-background font-mono text-xs"
                  data-testid={`config-value-${node.key}`}
                />
                {isSecret && (
                  <button
                    type="button"
                    onClick={() =>
                      setRevealedSecrets((prev) => {
                        const next = new Set(prev)
                        if (next.has(node.id)) next.delete(node.id)
                        else next.add(node.id)
                        return next
                      })
                    }
                    className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                    aria-label={secretVisible ? t('configEditor.hideSecret') : t('configEditor.revealSecret')}
                  >
                    {secretVisible ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                  </button>
                )}
              </div>
            )}
          </div>

          {/* Inline comment tag (read/edit for comment-supporting formats) */}
          {parsed.supportsComments && !isContainer && node.comment && (
            <span
              className="max-w-[180px] truncate rounded bg-muted/60 px-1.5 py-0.5 text-[11px] text-muted-foreground"
              title={node.comment}
            >
              # {node.comment}
            </span>
          )}

          {/* Type selector (for JSON/YAML/TOML) */}
          {parsed.supportsTypes && node.type !== 'protected' && (
            <select
              value={node.type}
              onChange={(e) => handleTypeChange(node, e.target.value as ConfigValueType)}
              aria-label={t('configEditor.valueTypeAria')}
              className="h-7 rounded border border-border/60 bg-background px-1.5 font-mono text-[11px] text-muted-foreground focus:outline-none focus:ring-1 focus:ring-primary"
            >
              <option value="string">str</option>
              <option value="number">num</option>
              <option value="boolean">bool</option>
              {format !== 'toml' && <option value="null">null</option>}
              {format !== 'toml' && <option value="object">obj</option>}
              {format !== 'toml' && <option value="array">arr</option>}
            </select>
          )}

          {/* Add child inside container */}
          {isContainer && (
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-7 w-7 text-muted-foreground hover:text-primary"
              title={t('configEditor.addChild')}
              aria-label={t('configEditor.addChild')}
              onClick={() => {
                const idx = (node.children?.length ?? 0) + 1
                const childId = `child-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
                commit((prev) =>
                  appendChildToTree(prev, node.id, {
                    id: childId,
                    key: node.type === 'array' ? String(idx - 1) : `key_${idx}`,
                    type: 'string',
                    value: '',
                  }),
                )
              }}
            >
              <Plus className="size-3.5" />
            </Button>
          )}

          {/* Delete entry */}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7 text-muted-foreground opacity-60 transition-opacity hover:text-destructive group-hover/row:opacity-100"
            aria-label={t('blockHandle.delete')}
            onClick={() => commit((prev) => removeNodeTree(prev, node.id))}
          >
            <Trash2 className="size-3.5" />
          </Button>
        </div>

        {isContainer && !isCollapsed && node.children && node.children.length > 0 && (
          <div className="mt-1 space-y-1">
            {node.children.map((child) =>
              renderNode(child, depth + 1, node.children!, node.type === 'array'),
            )}
          </div>
        )}
      </div>
    )
  }

  return (
    <div ref={containerRef} tabIndex={-1} className="space-y-3 focus:outline-none" data-testid="config-visual-editor">
      {/* Top status & search bar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-56">
            <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={t('configEditor.searchPlaceholder')}
              className="h-8 pl-8 pr-7 text-xs"
              data-testid="config-search-input"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                className="absolute right-2 top-2 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>

          <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300 tabular-nums">
            <CheckCircle2 className="size-3" />
            <span>
              {format.toUpperCase()} · {t('configEditor.entryCount', { count: totalLeaves })}
              {parsed.supportsComments ? ` · ${t('configEditor.commentsProtected')}` : ''}
            </span>
          </span>
        </div>

        <div className="flex items-center gap-1">
          {parsed.supportsNesting && (
            <>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-8 px-2 text-xs text-muted-foreground"
                onClick={() => setCollapsedIds(new Set())}
              >
                {t('configEditor.expandAll')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-8 px-2 text-xs text-muted-foreground"
                onClick={() => setCollapsedIds(new Set(collectContainerIds(nodes)))}
              >
                {t('configEditor.collapseAll')}
              </Button>
            </>
          )}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-8 w-8"
            disabled={historyCounts.undo === 0}
            onClick={handleUndo}
            title={t('toolbar.undo')}
            aria-label={t('toolbar.undo')}
          >
            <Undo2 className="size-3.5" />
          </Button>
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-8 w-8"
            disabled={historyCounts.redo === 0}
            onClick={handleRedo}
            title={t('toolbar.redo')}
            aria-label={t('toolbar.redo')}
          >
            <Redo2 className="size-3.5" />
          </Button>
          {parsed.supportsNesting && parsed.rootKind !== 'array' && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1 text-xs"
              onClick={() => setAddingSection((v) => !v)}
            >
              <FolderPlus className="size-3.5" />
              <span>{t('configEditor.addSection')}</span>
            </Button>
          )}
        </div>
      </div>

      {parsed.warnings.length > 0 && (
        <div className="rounded-xl border border-amber-500/35 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-900 dark:text-amber-200">
          {parsed.warnings.map((w, i) => (
            <p key={i}>{w}</p>
          ))}
        </div>
      )}

      {addingSection && (
        <div className="flex items-center gap-2 rounded-xl border border-border/70 bg-muted/20 p-2.5">
          <Input
            value={newSectionName}
            onChange={(e) => setNewSectionName(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Enter') {
                e.preventDefault()
                handleAddSection()
              } else if (e.key === 'Escape') {
                setAddingSection(false)
              }
            }}
            placeholder={t('configEditor.sectionNamePlaceholder')}
            className="h-8 max-w-xs bg-background font-mono text-xs"
            autoFocus
          />
          <Button type="button" size="sm" className="h-8 text-xs" onClick={handleAddSection}>
            {t('configEditor.addSection')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-8 text-xs"
            onClick={() => setAddingSection(false)}
          >
            {t('linkPicker.close')}
          </Button>
        </div>
      )}

      {/* Main key-value / tree list */}
      <div className="space-y-1.5 rounded-xl border border-border/70 bg-card/40 p-3">
        {nodes.length === 0 ? (
          <p className="py-8 text-center text-xs text-muted-foreground">
            {t('configEditor.emptyHint')}
          </p>
        ) : (
          nodes.map((node) => renderNode(node, 0, nodes, parsed.rootKind === 'array'))
        )}
      </div>

      {/* Add new root key-value entry */}
      <div className="flex flex-wrap items-center gap-2 rounded-xl border border-dashed border-border/80 bg-muted/15 p-3">
        {parsed.rootKind !== 'array' && (
          <Input
            value={newKey}
            onChange={(e) => setNewKey(e.target.value)}
            placeholder={t('configEditor.newKeyPlaceholder')}
            className="h-8 w-44 bg-background font-mono text-xs"
            data-testid="config-new-key-input"
          />
        )}
        <Input
          value={newVal}
          onChange={(e) => setNewVal(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            if (e.key === 'Enter') {
              e.preventDefault()
              handleAddRootEntry()
            }
          }}
          placeholder={t('configEditor.newValuePlaceholder')}
          className="h-8 flex-1 min-w-[160px] bg-background font-mono text-xs"
          data-testid="config-new-value-input"
        />
        <Button
          type="button"
          size="sm"
          variant="secondary"
          className="h-8 gap-1 text-xs"
          disabled={parsed.rootKind !== 'array' && !newKey.trim()}
          onClick={handleAddRootEntry}
          data-testid="config-add-entry-btn"
        >
          <Plus className="size-3.5" />
          <span>{t('configEditor.addEntry')}</span>
        </Button>
      </div>
    </div>
  )
})

export default StructuredConfigVisualEditor
