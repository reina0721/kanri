'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { lazyClient } from '@/lib/lazy'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  Check,
  Columns2,
  Download,
  FileText,
  GitFork,
  List,
  Loader2,
  Network,
  PanelRightOpen,
  RefreshCw,
  Save,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import {
  getNodeSaveCoordinator,
  subscribeExternalNodeVersion,
  syncCanonicalNodeCaches,
  type EditorConflictPolicy,
  type SaveConflictPayload,
} from '@/lib/sync/saveCoordinator'
import { mergeMindDocument3Way } from '@/lib/sync/suiteMergers'
import { usePaneSaveShortcut } from '@/lib/sync/usePaneSaveShortcut'
import { cn } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  isSidePeekEnabled,
  openInSidePeekIfEnabled,
} from '@/features/shell-power/sidePeekStore'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { triggerBrowserDownload } from '../api'
import '../i18n'
import { MindOutlinePane } from './MindOutlinePane'
import {
  countMindNodes,
  deleteMindNode,
  indentMindNode,
  insertChildNode,
  insertSiblingAfter,
  makeMindId,
  mindToFreeMindXml,
  mindToMarkdown,
  mindToSvg,
  outdentMindNode,
  parseMindDocument,
  updateMindNode,
  type MindDocument,
  type MindLayout,
  type MindNode,
  type MindViewMode,
} from './types'

export interface MindNotesStudioViewProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
  onConvertedToDoc?: (created: SpaceNode) => void
}

const MindMapCanvasDynamic = lazyClient(() => import('./MindMapCanvas'), {
  loading: () => (
    <div className="flex h-full items-center justify-center bg-muted/15">
      <Loader2 className="size-5 animate-spin text-muted-foreground" />
    </div>
  ),
})

function findMindNodeById(root: MindNode, targetId: string): MindNode | null {
  if (root.id === targetId) return root
  for (const child of root.children) {
    const found = findMindNodeById(child, targetId)
    if (found) return found
  }
  return null
}

function extractKanriDocLink(node: MindNode | null): { spaceId: string; nodeId: string } | null {
  if (!node) return null
  const hay = `${node.note ?? ''}\n${node.text ?? ''}`
  const match = hay.match(/\/s\/([^/\s?#]+)\/([^/\s?#)]+)/)
  if (!match || !match[1] || !match[2]) return null
  return {
    spaceId: decodeURIComponent(match[1]),
    nodeId: decodeURIComponent(match[2]),
  }
}

type SpaceNodeWithVersion = SpaceNode & { currentVersionNo?: number }

function readNodeVersionNo(node?: SpaceNode | null): number | undefined {
  if (!node) return undefined
  const ext = node as SpaceNodeWithVersion
  return ext.currentVersionNo ?? ext.versionNo
}

export function MindNotesStudioView({
  spaceId,
  node,
  readOnly = false,
  onConvertedToDoc,
}: MindNotesStudioViewProps) {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const sidePeekEnabled = isSidePeekEnabled(siteConfig)

  const autoSaveDebounceMs = siteConfig?.portal?.editorAutoSaveDebounceMs ?? 1500
  const conflictPolicy =
    (siteConfig?.portal?.editorConflictPolicy as EditorConflictPolicy | undefined) ??
    'auto_merge_clean'
  const maxTransientRetries = siteConfig?.portal?.editorMaxTransientSaveRetries ?? 2

  const [mode, setMode] = useState<MindViewMode>('dual')
  const [doc, setDoc] = useState<MindDocument | null>(null)
  const [selectedId, setSelectedId] = useState<string>('root')
  const [focusRequestId, setFocusRequestId] = useState<string | null>(null)
  const [dirty, setDirty] = useState(false)
  const dirtyRef = useRef(false)
  dirtyRef.current = dirty
  const [saving, setSaving] = useState(false)
  const [conflictPayload, setConflictPayload] = useState<SaveConflictPayload<string> | null>(null)
  const conflictPayloadRef = useRef<SaveConflictPayload<string> | null>(null)
  conflictPayloadRef.current = conflictPayload
  const [converting, setConverting] = useState(false)
  const [lastConvertedDoc, setLastConvertedDoc] = useState<{
    spaceId: string
    nodeId: string
    name: string
  } | null>(null)
  const containerRef = useRef<HTMLDivElement | null>(null)
  const autoSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const mountedRef = useRef(true)
  const nodeRef = useRef<SpaceNode>(node)
  nodeRef.current = node
  const docRef = useRef<MindDocument | null>(null)
  const hydratedNodeIdRef = useRef<string | null>(null)
  const lastSavedPayloadRef = useRef<string>('')
  const baseSnapshotRef = useRef<string>('')
  const flushMapEditRef = useRef<(() => void) | null>(null)
  const versionNoRef = useRef<number>(readNodeVersionNo(node) ?? 1)
  const editSeqRef = useRef(0)
  const savingRef = useRef(false)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  useEffect(() => {
    hydratedNodeIdRef.current = null
    lastSavedPayloadRef.current = ''
    baseSnapshotRef.current = ''
    versionNoRef.current = readNodeVersionNo(nodeRef.current) ?? 1
    setConflictPayload(null)
    if (autoSaveTimerRef.current) {
      clearTimeout(autoSaveTimerRef.current)
      autoSaveTimerRef.current = null
    }
  }, [node.nodeId])

  const handleOpenLinkedDocPeek = useCallback(
    (targetSpaceId: string, targetNodeId: string, title?: string) => {
      openInSidePeekIfEnabled({
        spaceId: targetSpaceId,
        nodeId: targetNodeId,
        title,
        siteConfig,
      })
    },
    [siteConfig],
  )

  const contentQuery = useQuery({
    queryKey: ['mind-content', spaceId, node.nodeId],
    queryFn: ({ signal }) => nodesAPI.readNodeTextContent(spaceId, node.nodeId, { signal }),
    enabled: Boolean(spaceId && node.nodeId),
    refetchOnWindowFocus: false,
  })

  useEffect(() => {
    if (contentQuery.isLoading) return
    if (hydratedNodeIdRef.current === node.nodeId) return
    hydratedNodeIdRef.current = node.nodeId
    const fallbackTitle = nodeRef.current.name.replace(/\.kmind$/i, '') || 'Central Topic'
    const parsed = parseMindDocument(contentQuery.data?.content, fallbackTitle)
    const serverVer = contentQuery.data?.versionNo ?? readNodeVersionNo(nodeRef.current) ?? 1
    versionNoRef.current = serverVer
    docRef.current = parsed
    const initialSerialized = JSON.stringify(parsed, null, 2)
    lastSavedPayloadRef.current = initialSerialized
    baseSnapshotRef.current = initialSerialized
    getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(serverVer, initialSerialized)
    setDoc(parsed)
    setSelectedId(parsed.root.id)
    setDirty(false)
    setConflictPayload(null)
  }, [contentQuery.data?.content, contentQuery.data?.versionNo, contentQuery.isLoading, node.nodeId, spaceId])

  // Subscribe to external version updates: fast-forward cleanly only when local tree is clean
  useEffect(() => {
    return subscribeExternalNodeVersion(spaceId, node.nodeId, (evt) => {
      if (evt.versionNo <= versionNoRef.current) return
      if (dirtyRef.current || savingRef.current || conflictPayloadRef.current) return
      void (async () => {
        try {
          const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
          if (!mountedRef.current || dirtyRef.current || savingRef.current || conflictPayloadRef.current) {
            return
          }
          const nextVer = latest.currentVersionNo ?? latest.versionNo ?? evt.versionNo
          if (nextVer <= versionNoRef.current) return
          const fallbackTitle = nodeRef.current.name.replace(/\.kmind$/i, '') || 'Central Topic'
          const parsed = parseMindDocument(latest.content, fallbackTitle)
          const serialized = JSON.stringify(parsed, null, 2)
          versionNoRef.current = nextVer
          docRef.current = parsed
          baseSnapshotRef.current = serialized
          lastSavedPayloadRef.current = serialized
          getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, serialized)
          setDoc(parsed)
          setDirty(false)
          syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
            currentVersionNo: nextVer,
            versionNo: nextVer,
            content: serialized,
          })
          queryClient.setQueryData(['mind-content', spaceId, node.nodeId], (prev: unknown) => {
            const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
            return { ...rec, content: serialized, versionNo: nextVer }
          })
          toast.info(t('occ.remoteUpdated', { version: nextVer }))
        } catch {
          // ignore transient reload error
        }
      })()
    })
  }, [node.nodeId, queryClient, spaceId, t])

  const persistDoc = useCallback(
    async (
      targetDoc: MindDocument | null,
      showToast: boolean,
      options?: { forceBaseVersionNo?: number },
    ) => {
      if (readOnly) return
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      if (!showToast && conflictPayloadRef.current && !options?.forceBaseVersionNo) {
        return
      }
      // Synchronously commit any active inline node edit in MindMapCanvas before serializing
      flushMapEditRef.current?.()
      const latestDoc = docRef.current ?? targetDoc
      if (!latestDoc) return

      const seqAtStart = editSeqRef.current
      const serialized = JSON.stringify(latestDoc, null, 2)
      // Deduplicate saves: skip identical snapshots so we never burn redundant versions
      if (!options?.forceBaseVersionNo && serialized === lastSavedPayloadRef.current) {
        if (mountedRef.current) {
          setDirty(false)
        }
        if (showToast) toast.success(t('fbmMind.savedToast'))
        return
      }

      const coordinator = getNodeSaveCoordinator<string>(spaceId, node.nodeId)
      const effectiveBaseVer = options?.forceBaseVersionNo ?? versionNoRef.current
      const effectiveBaseSnapshot = baseSnapshotRef.current || lastSavedPayloadRef.current || serialized
      if (options?.forceBaseVersionNo !== undefined) {
        coordinator.seedState(options.forceBaseVersionNo, effectiveBaseSnapshot)
      }

      savingRef.current = true
      setSaving(true)
      try {
        await coordinator.requestSave({
          snapshot: serialized,
          baseVersionNo: effectiveBaseVer,
          baseSnapshot: effectiveBaseSnapshot,
          conflictPolicy: options?.forceBaseVersionNo ? 'prompt_always' : conflictPolicy,
          maxTransientRetries,
          commit: async ({ snapshot, baseVersionNo, idempotencyKey }) => {
            const updated = await nodesAPI.updateFileContent(spaceId, node.nodeId, {
              baseVersionNo,
              idempotencyKey,
              content: snapshot,
              mimeType: 'application/vnd.kanri.mindnote+json',
              changeNote: showToast ? 'Save mindnote' : 'Auto-save mindnote',
            })
            const nextVer = readNodeVersionNo(updated) ?? (baseVersionNo ?? effectiveBaseVer) + 1
            return {
              versionNo: nextVer,
              updatedAt: updated.updatedAt,
              sizeBytes: updated.sizeBytes,
              blobHash: updated.blobHash,
            }
          },
          readLatestContent: async () => {
            const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
            return {
              content: latest.content ?? '',
              versionNo: latest.currentVersionNo ?? latest.versionNo,
            }
          },
          merger: mergeMindDocument3Way,
          onSaved: (res, savedSnapshot) => {
            versionNoRef.current = res.versionNo
            lastSavedPayloadRef.current = savedSnapshot
            baseSnapshotRef.current = savedSnapshot
            if (mountedRef.current) {
              setConflictPayload(null)
              if (editSeqRef.current === seqAtStart) {
                setDirty(false)
              }
            }
            syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
              currentVersionNo: res.versionNo,
              versionNo: res.versionNo,
              updatedAt: res.updatedAt,
              sizeBytes: res.sizeBytes,
              blobHash: res.blobHash,
              content: savedSnapshot,
            })
            queryClient.setQueryData(['mind-content', spaceId, node.nodeId], (prev: unknown) => {
              const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
              return { ...rec, content: savedSnapshot, versionNo: res.versionNo }
            })
            if (options?.forceBaseVersionNo !== undefined) {
              toast.success(t('occ.overwrittenToast'))
            } else if (showToast) {
              toast.success(t('fbmMind.savedToast'))
            }
          },
          onAutoMerged: (mergedJson, newVer, autoMergedCount) => {
            const fallbackTitle = nodeRef.current.name.replace(/\.kmind$/i, '') || 'Central Topic'
            const mergedDoc = parseMindDocument(mergedJson, fallbackTitle)
            const canonical = JSON.stringify(mergedDoc, null, 2)
            versionNoRef.current = newVer
            docRef.current = mergedDoc
            lastSavedPayloadRef.current = canonical
            baseSnapshotRef.current = canonical
            if (mountedRef.current) {
              setDoc(mergedDoc)
              setConflictPayload(null)
              setDirty(false)
            }
            syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
              currentVersionNo: newVer,
              versionNo: newVer,
              content: canonical,
            })
            queryClient.setQueryData(['mind-content', spaceId, node.nodeId], (prev: unknown) => {
              const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
              return { ...rec, content: canonical, versionNo: newVer }
            })
            toast.info(t('occ.autoMerged', { count: autoMergedCount }))
          },
          onConflict: (conflict) => {
            if (autoSaveTimerRef.current) {
              clearTimeout(autoSaveTimerRef.current)
              autoSaveTimerRef.current = null
            }
            if (mountedRef.current) {
              setConflictPayload(conflict)
            }
          },
          onError: (err) => {
            toast.error(mapApiError(err).message)
          },
        })
      } finally {
        savingRef.current = false
        if (mountedRef.current) {
          setSaving(false)
        }
      }
    },
    [conflictPolicy, maxTransientRetries, node.nodeId, queryClient, readOnly, spaceId, t],
  )

  const handleReloadLatest = useCallback(async () => {
    try {
      const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const fallbackTitle = nodeRef.current.name.replace(/\.kmind$/i, '') || 'Central Topic'
      const parsed = parseMindDocument(latest.content, fallbackTitle)
      const serialized = JSON.stringify(parsed, null, 2)
      const nextVer = latest.currentVersionNo ?? latest.versionNo ?? conflictPayload?.remoteVersionNo ?? versionNoRef.current
      versionNoRef.current = nextVer
      docRef.current = parsed
      baseSnapshotRef.current = serialized
      lastSavedPayloadRef.current = serialized
      getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, serialized)
      syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
        currentVersionNo: nextVer,
        versionNo: nextVer,
        content: serialized,
      })
      queryClient.setQueryData(['mind-content', spaceId, node.nodeId], (prev: unknown) => {
        const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
        return { ...rec, content: serialized, versionNo: nextVer }
      })
      if (mountedRef.current) {
        setDoc(parsed)
        setSelectedId(parsed.root.id)
        setConflictPayload(null)
        setDirty(false)
      }
      toast.success(t('occ.reloadedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }, [conflictPayload?.remoteVersionNo, node.nodeId, queryClient, spaceId, t])

  const handleForceOverwrite = useCallback(async () => {
    const targetVer = conflictPayload?.remoteVersionNo
    if (targetVer === undefined) {
      const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const ver = latest.currentVersionNo ?? latest.versionNo
      await persistDoc(docRef.current, true, { forceBaseVersionNo: ver })
      return
    }
    await persistDoc(docRef.current, true, { forceBaseVersionNo: targetVer })
  }, [conflictPayload?.remoteVersionNo, node.nodeId, persistDoc, spaceId])

  const mutateDoc = useCallback(
    (updater: (prev: MindDocument) => MindDocument) => {
      const current = docRef.current
      if (!current) return
      const next = updater(current)
      docRef.current = next
      setDoc(next)
      if (!readOnly) {
        editSeqRef.current += 1
        setDirty(true)
        if (!conflictPayloadRef.current) {
          if (autoSaveTimerRef.current) clearTimeout(autoSaveTimerRef.current)
          autoSaveTimerRef.current = setTimeout(() => {
            void persistDoc(docRef.current, false)
          }, autoSaveDebounceMs)
        }
      }
    },
    [autoSaveDebounceMs, persistDoc, readOnly],
  )

  // Focus-scoped Ctrl+S / Cmd+S manual save shortcut
  usePaneSaveShortcut(
    containerRef,
    () => {
      void persistDoc(docRef.current, true)
    },
    !readOnly,
  )

  // Warn before closing/reloading tab with unsaved mindnote edits
  useEffect(() => {
    if (readOnly || (!dirty && !saving)) return
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [dirty, saving, readOnly])

  useEffect(() => {
    return () => {
      if (autoSaveTimerRef.current) clearTimeout(autoSaveTimerRef.current)
    }
  }, [])

  const handleUpdateNode = useCallback(
    (nodeId: string, patch: Partial<Omit<MindNode, 'id' | 'children'>>) => {
      mutateDoc((prev) => ({
        ...prev,
        root: updateMindNode(prev.root, nodeId, patch),
      }))
    },
    [mutateDoc],
  )

  const handleAddChild = useCallback(
    (parentId: string) => {
      const created: MindNode = { id: makeMindId(), text: '', children: [] }
      mutateDoc((prev) => ({
        ...prev,
        root: insertChildNode(prev.root, parentId, created),
      }))
      setSelectedId(created.id)
      setFocusRequestId(created.id)
    },
    [mutateDoc],
  )

  const handleAddSibling = useCallback(
    (targetId: string) => {
      const created: MindNode = { id: makeMindId(), text: '', children: [] }
      mutateDoc((prev) => ({
        ...prev,
        root: insertSiblingAfter(prev.root, targetId, created),
      }))
      setSelectedId(created.id)
      setFocusRequestId(created.id)
    },
    [mutateDoc],
  )

  const handleIndent = useCallback(
    (nodeId: string) => {
      mutateDoc((prev) => ({
        ...prev,
        root: indentMindNode(prev.root, nodeId),
      }))
      setFocusRequestId(nodeId)
    },
    [mutateDoc],
  )

  const handleOutdent = useCallback(
    (nodeId: string) => {
      mutateDoc((prev) => ({
        ...prev,
        root: outdentMindNode(prev.root, nodeId),
      }))
      setFocusRequestId(nodeId)
    },
    [mutateDoc],
  )

  const handleDelete = useCallback(
    (nodeId: string) => {
      mutateDoc((prev) => ({
        ...prev,
        root: deleteMindNode(prev.root, nodeId),
      }))
      setSelectedId((prevSel) => (prevSel === nodeId ? docRef.current?.root.id ?? 'root' : prevSel))
    },
    [mutateDoc],
  )

  const baseFilename = useMemo(
    () => (node.name.replace(/\.kmind$/i, '') || 'mindnote').trim(),
    [node.name],
  )

  const handleExport = (format: 'md' | 'svg' | 'mm') => {
    if (!doc) return
    if (format === 'md') {
      const md = mindToMarkdown(doc)
      triggerBrowserDownload(new Blob([md], { type: 'text/markdown;charset=utf-8' }), `${baseFilename}.md`)
      toast.success(t('fbmMind.exportedToast', { format: 'Markdown' }))
    } else if (format === 'svg') {
      const svg = mindToSvg(doc)
      triggerBrowserDownload(new Blob([svg], { type: 'image/svg+xml;charset=utf-8' }), `${baseFilename}.svg`)
      toast.success(t('fbmMind.exportedToast', { format: 'SVG' }))
    } else {
      const mm = mindToFreeMindXml(doc)
      triggerBrowserDownload(new Blob([mm], { type: 'application/xml;charset=utf-8' }), `${baseFilename}.mm`)
      toast.success(t('fbmMind.exportedToast', { format: 'FreeMind (.mm)' }))
    }
  }

  const handleConvertToCloudDoc = async () => {
    if (!doc || converting) return
    setConverting(true)
    try {
      const mdContent = mindToMarkdown(doc)
      const docName = `${baseFilename}.md`
      const created = await nodesAPI.createFile(spaceId, {
        parentId: node.parentId ?? undefined,
        name: docName,
        content: mdContent,
        mimeType: 'text/markdown',
        changeNote: `Converted from ${node.name}`,
      })
      await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      setLastConvertedDoc({ spaceId, nodeId: created.nodeId, name: created.name })
      toast.success(t('fbmMind.convertedDocToast', { name: created.name }))
      onConvertedToDoc?.(created)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setConverting(false)
    }
  }

  if (contentQuery.isLoading || !doc) {
    return (
      <div className="flex h-[70vh] flex-col items-center justify-center gap-2 rounded-2xl border bg-card">
        <Loader2 className="size-6 animate-spin text-cyan-600" />
        <span className="text-xs text-muted-foreground">{t('fbmMind.loading')}</span>
      </div>
    )
  }

  const layout: MindLayout = doc.layout ?? 'mindmap'
  const totalNodes = countMindNodes(doc.root)
  const selectedMindNode = findMindNodeById(doc.root, selectedId)
  const selectedLinkedDoc = extractKanriDocLink(selectedMindNode)
  const headerLinkedDoc = selectedLinkedDoc
    ? {
        spaceId: selectedLinkedDoc.spaceId,
        nodeId: selectedLinkedDoc.nodeId,
        title: selectedMindNode?.text || undefined,
      }
    : lastConvertedDoc
      ? {
          spaceId: lastConvertedDoc.spaceId,
          nodeId: lastConvertedDoc.nodeId,
          title: lastConvertedDoc.name,
        }
      : null

  return (
    <div
      ref={containerRef}
      className="flex h-[calc(100dvh-9rem)] min-h-[580px] flex-col overflow-hidden rounded-2xl border bg-background shadow-xs"
      data-testid="mindnotes-studio-view"
    >
      {/* Studio Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-card/80 px-3.5 py-2">
        {/* Left: Mode Switcher */}
        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex items-center rounded-lg border bg-muted/40 p-0.5">
            {(
              [
                { id: 'outline', icon: <List className="size-3.5" /> },
                { id: 'mindmap', icon: <Network className="size-3.5" /> },
                { id: 'dual', icon: <Columns2 className="size-3.5" /> },
              ] as const
            ).map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setMode(item.id)}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer',
                  mode === item.id
                    ? 'bg-background text-foreground shadow-2xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {item.icon}
                <span>{t(`fbmMind.modes.${item.id}`)}</span>
              </button>
            ))}
          </div>

          {mode !== 'outline' && (
            <Select
              value={layout}
              onValueChange={(v) =>
                mutateDoc((prev) => ({ ...prev, layout: v as MindLayout }))
              }
            >
              <SelectTrigger className="h-8 w-[156px] text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="right">{t('fbmMind.layouts.right')}</SelectItem>
                <SelectItem value="mindmap">{t('fbmMind.layouts.mindmap')}</SelectItem>
                <SelectItem value="org">{t('fbmMind.layouts.org')}</SelectItem>
              </SelectContent>
            </Select>
          )}

          <Badge variant="secondary" className="tabular-nums hidden text-[11px] sm:inline-flex">
            {t('fbmMind.nodesCount', { count: totalNodes })}
          </Badge>
        </div>

        {/* Right: Linked Doc Side Peek, Save, Export, Convert to Cloud Doc */}
        <div className="flex flex-wrap items-center gap-1.5">
          {sidePeekEnabled && headerLinkedDoc && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              className="h-7 gap-1 px-2.5 text-xs"
              data-testid="mindnotes-linked-doc-side-peek"
              onClick={() =>
                handleOpenLinkedDocPeek(
                  headerLinkedDoc.spaceId,
                  headerLinkedDoc.nodeId,
                  headerLinkedDoc.title,
                )
              }
            >
              <PanelRightOpen className="size-3.5" />
              <span className="hidden sm:inline">
                {t('shell.sidePeek.openLinkedDoc', { defaultValue: 'Peek Linked Doc' })}
              </span>
            </Button>
          )}

          {!readOnly && (
            <span className="hidden items-center gap-1 text-xs text-muted-foreground md:inline-flex">
              {saving ? (
                <>
                  <Loader2 className="size-3 animate-spin" />
                  {t('fbmMind.saving')}
                </>
              ) : dirty ? (
                t('fbmMind.unsaved')
              ) : (
                <>
                  <Check className="size-3 text-emerald-600" />
                  {t('fbmMind.saved')}
                </>
              )}
            </span>
          )}

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button type="button" variant="outline" size="sm" className="h-7 gap-1 px-2.5 text-xs">
                <Download className="size-3.5" />
                {t('fbmMind.exportBtn')}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onClick={() => handleExport('md')}>
                <FileText className="size-4 text-blue-500" />
                {t('fbmMind.exportMarkdown')}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => handleExport('svg')}>
                <Network className="size-4 text-cyan-600" />
                {t('fbmMind.exportSvg')}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => handleExport('mm')}>
                <GitFork className="size-4 text-violet-500" />
                {t('fbmMind.exportFreemind')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>

          {!readOnly && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 gap-1 px-2.5 text-xs"
              disabled={converting}
              onClick={() => void handleConvertToCloudDoc()}
            >
              {converting ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileText className="size-3.5 text-blue-500" />
              )}
              {converting ? t('fbmMind.convertingDoc') : t('fbmMind.convertToDoc')}
            </Button>
          )}

          {!readOnly && (
            <Button
              type="button"
              size="sm"
              className="h-7 gap-1 px-2.5 text-xs"
              disabled={saving}
              onClick={() => void persistDoc(docRef.current ?? doc, true)}
            >
              {saving ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Save className="size-3.5" />
              )}
              {t('fbmMind.saveNow')}
            </Button>
          )}
        </div>
      </div>

      {/* Inline Version Conflict Banner */}
      {conflictPayload && (
        <div
          className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-destructive/30 bg-destructive/5 px-3.5 py-2 text-xs"
          data-testid="mindnotes-conflict-banner"
        >
          <div className="flex min-w-0 items-center gap-2 text-destructive">
            <AlertTriangle className="size-4 shrink-0" />
            <div className="min-w-0">
              <span className="font-semibold">
                {t('occ.conflictBannerTitle', {
                  version: conflictPayload.remoteVersionNo ?? '?',
                })}
              </span>
              <span className="ml-2 text-muted-foreground">{t('occ.conflictBannerDesc')}</span>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 text-xs"
              onClick={() => void handleReloadLatest()}
            >
              <RefreshCw className="size-3" />
              {t('occ.reloadLatest')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="destructive"
              className="h-7 gap-1 text-xs"
              onClick={() => void handleForceOverwrite()}
            >
              <Save className="size-3" />
              {t('occ.keepMine')}
            </Button>
          </div>
        </div>
      )}

      {/* Main Workspace */}
      <div
        className={cn(
          'grid min-h-0 flex-1',
          mode === 'dual' ? 'grid-cols-1 lg:grid-cols-2' : 'grid-cols-1',
        )}
      >
        {(mode === 'outline' || mode === 'dual') && (
          <div className={cn('min-h-0 overflow-hidden', mode === 'dual' && 'border-b lg:border-b-0 lg:border-r')}>
            <MindOutlinePane
              root={doc.root}
              selectedId={selectedId}
              focusRequestId={focusRequestId}
              readOnly={readOnly}
              onSelect={setSelectedId}
              onUpdateNode={handleUpdateNode}
              onAddSibling={handleAddSibling}
              onAddChild={handleAddChild}
              onIndent={handleIndent}
              onOutdent={handleOutdent}
              onDelete={handleDelete}
              onClearFocusRequest={() => setFocusRequestId(null)}
            />
          </div>
        )}

        {(mode === 'mindmap' || mode === 'dual') && (
          <div className="min-h-[360px] overflow-hidden">
            <MindMapCanvasDynamic
              root={doc.root}
              layout={layout}
              selectedId={selectedId}
              readOnly={readOnly}
              sidePeekEnabled={sidePeekEnabled}
              flushActiveEditRef={flushMapEditRef}
              onOpenLinkedDoc={handleOpenLinkedDocPeek}
              onSelect={setSelectedId}
              onUpdateNode={handleUpdateNode}
              onAddChild={handleAddChild}
              onAddSibling={handleAddSibling}
              onDelete={handleDelete}
            />
          </div>
        )}
      </div>
    </div>
  )
}
