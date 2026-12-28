'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Excalidraw,
  exportToBlob,
  exportToSvg,
  getSceneVersion,
} from '@excalidraw/excalidraw'
import '@excalidraw/excalidraw/index.css'
import type {
  AppState,
  BinaryFileData,
  BinaryFiles,
  ExcalidrawImperativeAPI,
  ExcalidrawInitialDataState,
} from '@excalidraw/excalidraw/types'
import {
  AlertTriangle,
  Check,
  ChevronLeft,
  ChevronRight,
  Download,
  Image as ImageIcon,
  Loader2,
  Maximize2,
  Minimize2,
  Presentation,
  RefreshCw,
  Save,
} from 'lucide-react'
import { toast } from 'sonner'
import { feedbackAPI, mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import {
  getNodeSaveCoordinator,
  subscribeExternalNodeVersion,
  syncCanonicalNodeCaches,
  type EditorConflictPolicy,
  type SaveConflictPayload,
} from '@/lib/sync/saveCoordinator'
import { mergeExcalidraw3Way } from '@/lib/sync/suiteMergers'
import { usePaneSaveShortcut } from '@/lib/sync/usePaneSaveShortcut'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { triggerBrowserDownload } from '../api'
import '../i18n'

export interface ExcalidrawCanvasProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
}

interface CasAssetMeta {
  sha256: string
  mimeType: string
  sizeBytes: number
}

interface PersistedBoardScene {
  type: 'excalidraw'
  version: number
  source: string
  elements: unknown[]
  appState?: Record<string, unknown>
  files?: BinaryFiles
  kanriCasAssets?: Record<string, CasAssetMeta>
}

function mapLocaleToExcalidrawLang(lang: string): string {
  const lower = (lang || 'zh-Hans').toLowerCase()
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk')) {
    return 'zh-TW'
  }
  if (lower.startsWith('zh')) return 'zh-CN'
  if (lower.startsWith('ja')) return 'ja-JP'
  if (lower.startsWith('ko')) return 'ko-KR'
  return 'en'
}

async function dataUrlToFile(dataUrl: string, filename: string, mimeType: string): Promise<File> {
  const res = await fetch(dataUrl)
  const blob = await res.blob()
  return new File([blob], filename, { type: mimeType || blob.type || 'image/png' })
}

async function compressDataUrlIfLarge(
  dataUrl: string,
  mimeType: string,
): Promise<{ dataURL: string; mimeType: string }> {
  // Keep vector / small rasters untouched
  if (!dataUrl.startsWith('data:image/') || mimeType === 'image/svg+xml' || dataUrl.length < 240_000) {
    return { dataURL: dataUrl, mimeType }
  }
  return new Promise((resolve) => {
    const img = new Image()
    img.onload = () => {
      try {
        const maxDim = 1440
        const scale = Math.min(1, maxDim / Math.max(img.width || 1, img.height || 1))
        const w = Math.max(1, Math.round((img.width || 1) * scale))
        const h = Math.max(1, Math.round((img.height || 1) * scale))
        const canvas = document.createElement('canvas')
        canvas.width = w
        canvas.height = h
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          resolve({ dataURL: dataUrl, mimeType })
          return
        }
        ctx.drawImage(img, 0, 0, w, h)
        const compressed = canvas.toDataURL('image/webp', 0.82)
        if (compressed.length < dataUrl.length) {
          resolve({ dataURL: compressed, mimeType: 'image/webp' })
        } else {
          resolve({ dataURL: dataUrl, mimeType })
        }
      } catch {
        resolve({ dataURL: dataUrl, mimeType })
      }
    }
    img.onerror = () => resolve({ dataURL: dataUrl, mimeType })
    img.src = dataUrl
  })
}

type SpaceNodeWithVersion = SpaceNode & { currentVersionNo?: number }

function readNodeVersionNo(node?: SpaceNode | null): number | undefined {
  if (!node) return undefined
  const ext = node as SpaceNodeWithVersion
  return ext.currentVersionNo ?? ext.versionNo
}

export default function ExcalidrawCanvas({
  spaceId,
  node,
  readOnly = false,
}: ExcalidrawCanvasProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)

  const autoSaveDebounceMs = siteConfig?.portal?.editorAutoSaveDebounceMs ?? 1500
  const conflictPolicy =
    (siteConfig?.portal?.editorConflictPolicy as EditorConflictPolicy | undefined) ??
    'auto_merge_clean'
  const maxTransientRetries = siteConfig?.portal?.editorMaxTransientSaveRetries ?? 2

  const [excalidrawAPI, setExcalidrawAPI] = useState<ExcalidrawImperativeAPI | null>(null)
  const [isDark, setIsDark] = useState<boolean>(() =>
    typeof document !== 'undefined' && document.documentElement.classList.contains('dark'),
  )
  const [dirty, setDirty] = useState(false)
  const dirtyRef = useRef(false)
  dirtyRef.current = dirty
  const [saving, setSaving] = useState(false)
  const [conflictPayload, setConflictPayload] = useState<SaveConflictPayload<string> | null>(null)
  const conflictPayloadRef = useRef<SaveConflictPayload<string> | null>(null)
  conflictPayloadRef.current = conflictPayload
  const [presenting, setPresenting] = useState(false)
  const [slideIdx, setSlideIdx] = useState(0)
  const [frameIds, setFrameIds] = useState<string[]>([])

  const containerRef = useRef<HTMLDivElement | null>(null)
  const excalidrawApiRef = useRef<ExcalidrawImperativeAPI | null>(null)
  const mountedRef = useRef(true)
  const applyingRemoteRef = useRef(false)
  const frozenInitialDataRef = useRef<{
    nodeId: string
    data: ExcalidrawInitialDataState
  } | null>(null)
  const lastSavedVersionRef = useRef<string>('')
  const lastSavedPayloadRef = useRef<string>('')
  const baseSnapshotRef = useRef<string>('')
  const latestSceneRef = useRef<{
    elements: readonly unknown[]
    appState: Partial<AppState>
    files: BinaryFiles
  } | null>(null)
  const casAssetsRef = useRef<Record<string, CasAssetMeta>>({})
  const uploadingFileIdsRef = useRef<Set<string>>(new Set())
  const autoSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const initializedRef = useRef(false)
  const nodeRef = useRef<SpaceNode>(node)
  nodeRef.current = node
  const versionNoRef = useRef<number>(readNodeVersionNo(node) ?? 1)
  const savingRef = useRef(false)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  // Reset per-node mutable refs when switching boards
  useEffect(() => {
    if (frozenInitialDataRef.current && frozenInitialDataRef.current.nodeId !== node.nodeId) {
      frozenInitialDataRef.current = null
    }
    initializedRef.current = false
    lastSavedVersionRef.current = ''
    lastSavedPayloadRef.current = ''
    baseSnapshotRef.current = ''
    latestSceneRef.current = null
    casAssetsRef.current = {}
    uploadingFileIdsRef.current.clear()
    versionNoRef.current = readNodeVersionNo(nodeRef.current) ?? 1
    setConflictPayload(null)
    setDirty(false)
    return () => {
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      excalidrawApiRef.current = null
      queueMicrotask(() => {
        if (mountedRef.current) {
          setExcalidrawAPI(null)
        }
      })
    }
  }, [node.nodeId])

  const handleExcalidrawAPI = useCallback((api: ExcalidrawImperativeAPI) => {
    if (excalidrawApiRef.current === api) return
    excalidrawApiRef.current = api
    queueMicrotask(() => {
      if (mountedRef.current) {
        setExcalidrawAPI(api)
      }
    })
  }, [])

  const uiOptions = useMemo(
    () => ({
      canvasActions: {
        loadScene: !readOnly,
        saveToActiveFile: false,
        export: { saveFileToDisk: true },
        toggleTheme: false,
      },
    }),
    [readOnly],
  )

  // Observe document dark class so themeMode='system' stays in sync with Excalidraw
  useEffect(() => {
    const sync = () => {
      setIsDark(document.documentElement.classList.contains('dark'))
    }
    sync()
    const observer = new MutationObserver(sync)
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class'],
    })
    return () => observer.disconnect()
  }, [themeMode])

  const contentQuery = useQuery({
    queryKey: ['board-content', spaceId, node.nodeId],
    queryFn: ({ signal }) => nodesAPI.readNodeTextContent(spaceId, node.nodeId, { signal }),
    enabled: Boolean(spaceId && node.nodeId),
    refetchOnWindowFocus: false,
  })

  useEffect(() => {
    const serverVer = contentQuery.data?.versionNo
    if (typeof serverVer === 'number' && serverVer > 0 && !savingRef.current && !dirtyRef.current) {
      versionNoRef.current = serverVer
    }
  }, [contentQuery.data?.versionNo, node.nodeId])

  const initialData = useMemo<ExcalidrawInitialDataState | null>(() => {
    if (frozenInitialDataRef.current?.nodeId === node.nodeId) {
      return frozenInitialDataRef.current.data
    }
    if (contentQuery.isLoading) return null
    const raw = contentQuery.data?.content
    let resolved: ExcalidrawInitialDataState
    if (!raw || !raw.trim()) {
      resolved = {
        elements: [],
        appState: { viewBackgroundColor: '#ffffff' },
        files: {},
      }
    } else {
      try {
        const parsed = JSON.parse(raw) as Partial<PersistedBoardScene>
        if (parsed.kanriCasAssets && typeof parsed.kanriCasAssets === 'object') {
          casAssetsRef.current = { ...parsed.kanriCasAssets }
        }
        const elements = Array.isArray(parsed.elements) ? parsed.elements : []
        const files = (parsed.files && typeof parsed.files === 'object'
          ? parsed.files
          : {}) as BinaryFiles
        const rawAppState = (parsed.appState && typeof parsed.appState === 'object'
          ? parsed.appState
          : {}) as Record<string, unknown>
        const { collaborators: _ignoreCollab, ...safeAppState } = rawAppState
        resolved = {
          elements: elements as ExcalidrawInitialDataState['elements'],
          appState: safeAppState as ExcalidrawInitialDataState['appState'],
          files,
        }
      } catch {
        resolved = {
          elements: [],
          appState: { viewBackgroundColor: '#ffffff' },
          files: {},
        }
      }
    }
    frozenInitialDataRef.current = { nodeId: node.nodeId, data: resolved }
    return resolved
  }, [contentQuery.data?.content, contentQuery.isLoading, node.nodeId])

  // Deduplicate dropped/pasted images via CAS upload
  const deduplicateFilesToCas = useCallback(
    async (files: BinaryFiles) => {
      if (readOnly) return
      const entries = Object.entries(files ?? {})
      const pending: Array<[string, BinaryFileData]> = []
      for (const [fileId, fileData] of entries) {
        if (!fileData?.dataURL?.startsWith('data:')) continue
        if (casAssetsRef.current[fileId] || uploadingFileIdsRef.current.has(fileId)) continue
        pending.push([fileId, fileData])
      }
      if (pending.length === 0) return

      let uploadedCount = 0
      for (const [fileId, fileData] of pending) {
        uploadingFileIdsRef.current.add(fileId)
        try {
          const mime = fileData.mimeType || 'image/png'
          const ext = mime.split('/')[1]?.split('+')[0] || 'png'
          const file = await dataUrlToFile(fileData.dataURL, `board-${fileId}.${ext}`, mime)
          const uploaded = await feedbackAPI.uploadBlobQuick(file)
          casAssetsRef.current[fileId] = {
            sha256: uploaded.sha256,
            mimeType: uploaded.mimeType,
            sizeBytes: uploaded.sizeBytes,
          }
          // Compress oversized inline preview cache to keep board JSON compact
          const compact = await compressDataUrlIfLarge(fileData.dataURL, mime)
          if (latestSceneRef.current?.files?.[fileId]) {
            latestSceneRef.current.files[fileId] = {
              ...latestSceneRef.current.files[fileId],
              dataURL: compact.dataURL as BinaryFileData['dataURL'],
              mimeType: compact.mimeType as BinaryFileData['mimeType'],
            }
          }
          uploadedCount += 1
        } catch {
          // Keep inline dataURL gracefully if CAS upload unavailable
        } finally {
          uploadingFileIdsRef.current.delete(fileId)
        }
      }

      if (uploadedCount > 0) {
        toast.success(t('fbmBoard.casUploaded', { count: uploadedCount }))
      }
    },
    [readOnly, t],
  )

  const serializeBoardScene = useCallback(
    (
      elements: readonly unknown[],
      appState: Partial<AppState>,
      files: BinaryFiles,
    ): string => {
      const usedFileIds = new Set<string>()
      for (const el of elements) {
        const rec = el as { isDeleted?: boolean; fileId?: string }
        if (!rec.isDeleted && rec.fileId) {
          usedFileIds.add(rec.fileId)
        }
      }
      const compactFiles: BinaryFiles = {}
      const compactCas: Record<string, CasAssetMeta> = {}
      for (const [fid, fdata] of Object.entries(files ?? {})) {
        if (usedFileIds.size === 0 || usedFileIds.has(fid)) {
          compactFiles[fid] = fdata
          if (casAssetsRef.current[fid]) {
            compactCas[fid] = casAssetsRef.current[fid]
          }
        }
      }

      const payload: PersistedBoardScene = {
        type: 'excalidraw',
        version: 2,
        source: 'kanri-web',
        elements: [...elements],
        appState: {
          viewBackgroundColor: appState.viewBackgroundColor ?? '#ffffff',
          gridSize: appState.gridSize ?? null,
        },
        files: compactFiles,
        kanriCasAssets: compactCas,
      }
      return JSON.stringify(payload)
    },
    [],
  )

  const applyScenePayloadToCanvas = useCallback((rawPayload: string) => {
    const api = excalidrawApiRef.current
    if (!api) return
    try {
      const parsed = JSON.parse(rawPayload) as Partial<PersistedBoardScene>
      if (parsed.kanriCasAssets && typeof parsed.kanriCasAssets === 'object') {
        casAssetsRef.current = { ...parsed.kanriCasAssets }
      }
      const elements = Array.isArray(parsed.elements) ? parsed.elements : []
      const files = (parsed.files && typeof parsed.files === 'object'
        ? parsed.files
        : {}) as BinaryFiles
      applyingRemoteRef.current = true
      try {
        if (Object.keys(files).length > 0 && typeof api.addFiles === 'function') {
          api.addFiles(Object.values(files))
        }
        api.updateScene({
          elements: elements as Parameters<ExcalidrawImperativeAPI['updateScene']>[0]['elements'],
        })
        lastSavedVersionRef.current = `${getSceneVersion(elements as Parameters<typeof getSceneVersion>[0])}:${Object.keys(files).length}`
      } finally {
        applyingRemoteRef.current = false
      }
    } catch {
      // ignore malformed remote scene JSON
    }
  }, [])

  // Subscribe to external version updates: fast-forward cleanly only when local canvas is clean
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
          const raw = latest.content ?? ''
          applyScenePayloadToCanvas(raw)
          versionNoRef.current = nextVer
          baseSnapshotRef.current = raw
          lastSavedPayloadRef.current = raw
          getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, raw)
          syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
            currentVersionNo: nextVer,
            versionNo: nextVer,
            content: raw,
          })
          queryClient.setQueryData(['board-content', spaceId, node.nodeId], (prev: unknown) => {
            const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
            return { ...rec, content: raw, versionNo: nextVer }
          })
          toast.info(t('occ.remoteUpdated', { version: nextVer }))
        } catch {
          // ignore transient reload error
        }
      })()
    })
  }, [applyScenePayloadToCanvas, node.nodeId, queryClient, spaceId, t])

  const persistScene = useCallback(
    async (showToast: boolean, options?: { forceBaseVersionNo?: number }) => {
      if (readOnly) return
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      if (!showToast && conflictPayloadRef.current && !options?.forceBaseVersionNo) {
        return
      }

      // Commit any active Excalidraw text-element <textarea> before snapshotting elements
      if (typeof document !== 'undefined') {
        const activeEl = document.activeElement as HTMLElement | null
        if (activeEl && activeEl !== document.body && typeof activeEl.blur === 'function') {
          activeEl.blur()
          await new Promise<void>((resolve) => {
            window.requestAnimationFrame(() => resolve())
          })
        }
      }

      const scene = excalidrawApiRef.current
        ? {
            elements: excalidrawApiRef.current.getSceneElements(),
            appState: excalidrawApiRef.current.getAppState(),
            files: excalidrawApiRef.current.getFiles(),
          }
        : latestSceneRef.current
      if (!scene) return

      const { elements, appState, files } = scene
      const serialized = serializeBoardScene(elements, appState, files)

      // Deduplicate saves: skip identical snapshots so we never burn redundant versions
      if (!options?.forceBaseVersionNo && serialized === lastSavedPayloadRef.current) {
        if (mountedRef.current) {
          setDirty(false)
        }
        if (showToast) {
          toast.success(t('fbmBoard.savedToast'))
        }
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
              mimeType: 'application/vnd.kanri.whiteboard+json',
              changeNote: showToast ? 'Whiteboard snapshot' : 'Auto-save whiteboard',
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
          merger: mergeExcalidraw3Way,
          onSaved: (res, savedSnapshot) => {
            versionNoRef.current = res.versionNo
            lastSavedPayloadRef.current = savedSnapshot
            baseSnapshotRef.current = savedSnapshot

            const savedVersionKey = `${getSceneVersion(elements as Parameters<typeof getSceneVersion>[0])}:${Object.keys(files ?? {}).length}`
            lastSavedVersionRef.current = savedVersionKey

            const latestKey = latestSceneRef.current
              ? `${getSceneVersion(latestSceneRef.current.elements as Parameters<typeof getSceneVersion>[0])}:${Object.keys(latestSceneRef.current.files ?? {}).length}`
              : savedVersionKey
            if (mountedRef.current) {
              setConflictPayload(null)
              if (latestKey === savedVersionKey) {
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
            queryClient.setQueryData(['board-content', spaceId, node.nodeId], (prev: unknown) => {
              const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
              return { ...rec, content: savedSnapshot, versionNo: res.versionNo }
            })
            if (options?.forceBaseVersionNo !== undefined) {
              toast.success(t('occ.overwrittenToast'))
            } else if (showToast) {
              toast.success(t('fbmBoard.savedToast'))
            }
          },
          onAutoMerged: (mergedJson, newVer, autoMergedCount) => {
            applyScenePayloadToCanvas(mergedJson)
            versionNoRef.current = newVer
            lastSavedPayloadRef.current = mergedJson
            baseSnapshotRef.current = mergedJson
            if (mountedRef.current) {
              setConflictPayload(null)
              setDirty(false)
            }
            syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
              currentVersionNo: newVer,
              versionNo: newVer,
              content: mergedJson,
            })
            queryClient.setQueryData(['board-content', spaceId, node.nodeId], (prev: unknown) => {
              const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
              return { ...rec, content: mergedJson, versionNo: newVer }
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
    [
      applyScenePayloadToCanvas,
      conflictPolicy,
      maxTransientRetries,
      node.nodeId,
      queryClient,
      readOnly,
      serializeBoardScene,
      spaceId,
      t,
    ],
  )

  const handleReloadLatest = useCallback(async () => {
    try {
      const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const raw = latest.content ?? ''
      const nextVer = latest.currentVersionNo ?? latest.versionNo ?? conflictPayload?.remoteVersionNo ?? versionNoRef.current
      applyScenePayloadToCanvas(raw)
      versionNoRef.current = nextVer
      baseSnapshotRef.current = raw
      lastSavedPayloadRef.current = raw
      getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, raw)
      syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
        currentVersionNo: nextVer,
        versionNo: nextVer,
        content: raw,
      })
      queryClient.setQueryData(['board-content', spaceId, node.nodeId], (prev: unknown) => {
        const rec = (prev && typeof prev === 'object' ? prev : {}) as Record<string, unknown>
        return { ...rec, content: raw, versionNo: nextVer }
      })
      if (mountedRef.current) {
        setConflictPayload(null)
        setDirty(false)
      }
      toast.success(t('occ.reloadedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }, [applyScenePayloadToCanvas, conflictPayload?.remoteVersionNo, node.nodeId, queryClient, spaceId, t])

  const handleForceOverwrite = useCallback(async () => {
    const targetVer = conflictPayload?.remoteVersionNo
    if (targetVer === undefined) {
      const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const ver = latest.currentVersionNo ?? latest.versionNo
      await persistScene(true, { forceBaseVersionNo: ver })
      return
    }
    await persistScene(true, { forceBaseVersionNo: targetVer })
  }, [conflictPayload?.remoteVersionNo, node.nodeId, persistScene, spaceId])

  const handleSceneChange = useCallback(
    (elements: readonly unknown[], appState: AppState, files: BinaryFiles) => {
      if (applyingRemoteRef.current) return
      latestSceneRef.current = { elements, appState, files }
      const versionKey = `${getSceneVersion(elements as Parameters<typeof getSceneVersion>[0])}:${Object.keys(files ?? {}).length}`

      if (!initializedRef.current) {
        initializedRef.current = true
        lastSavedVersionRef.current = versionKey
        const initialSerialized = serializeBoardScene(elements, appState, files)
        lastSavedPayloadRef.current = initialSerialized
        baseSnapshotRef.current = initialSerialized
        getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(
          versionNoRef.current,
          initialSerialized,
        )
        return
      }

      if (versionKey === lastSavedVersionRef.current) return
      setDirty(true)
      void deduplicateFilesToCas(files)

      if (!readOnly && !conflictPayloadRef.current) {
        if (autoSaveTimerRef.current) clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = setTimeout(() => {
          void persistScene(false)
        }, autoSaveDebounceMs)
      }
    },
    [autoSaveDebounceMs, deduplicateFilesToCas, node.nodeId, persistScene, readOnly, serializeBoardScene, spaceId],
  )

  // Focus-scoped Ctrl+S / Cmd+S manual snapshot shortcut
  usePaneSaveShortcut(
    containerRef,
    () => {
      void persistScene(true)
    },
    !readOnly,
  )

  // Warn before closing/reloading tab with unsaved whiteboard changes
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

  const handleExportSvg = async () => {
    if (!excalidrawAPI) return
    try {
      const elements = excalidrawAPI.getSceneElements()
      const appState = excalidrawAPI.getAppState()
      const files = excalidrawAPI.getFiles()
      const svg = await exportToSvg({
        elements,
        appState: {
          ...appState,
          exportWithDarkMode: isDark,
          exportBackground: true,
        },
        files,
      })
      const serialized = new XMLSerializer().serializeToString(svg)
      const blob = new Blob([serialized], { type: 'image/svg+xml;charset=utf-8' })
      const baseName = node.name.replace(/\.(kboard|excalidraw)$/i, '') || 'whiteboard'
      triggerBrowserDownload(blob, `${baseName}.svg`)
      toast.success(t('fbmBoard.exportedToast', { format: 'SVG' }))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleExportPng = async () => {
    if (!excalidrawAPI) return
    try {
      const elements = excalidrawAPI.getSceneElements()
      const appState = excalidrawAPI.getAppState()
      const files = excalidrawAPI.getFiles()
      const blob = await exportToBlob({
        elements,
        appState: {
          ...appState,
          exportWithDarkMode: isDark,
          exportBackground: true,
        },
        files,
        mimeType: 'image/png',
      })
      const baseName = node.name.replace(/\.(kboard|excalidraw)$/i, '') || 'whiteboard'
      triggerBrowserDownload(blob, `${baseName}.png`)
      toast.success(t('fbmBoard.exportedToast', { format: 'PNG' }))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  // Fullscreen Frame Presentation Walk
  const focusSlide = useCallback(
    (index: number, ids: string[]) => {
      if (!excalidrawAPI) return
      const allElements = excalidrawAPI.getSceneElements()
      if (ids.length === 0) {
        excalidrawAPI.scrollToContent(allElements, { fitToContent: true, animate: true })
        return
      }
      const targetId = ids[Math.max(0, Math.min(index, ids.length - 1))]
      const frame = allElements.find((el) => el.id === targetId)
      if (frame) {
        excalidrawAPI.scrollToContent([frame], { fitToContent: true, animate: true })
      }
    },
    [excalidrawAPI],
  )

  const enterPresentation = async () => {
    if (!excalidrawAPI) return
    const frames = excalidrawAPI
      .getSceneElements()
      .filter((el) => !el.isDeleted && el.type === 'frame')
      .sort((a, b) => (Math.abs(a.y - b.y) > 120 ? a.y - b.y : a.x - b.x))
    const ids = frames.map((f) => f.id)
    setFrameIds(ids)
    setSlideIdx(0)
    setPresenting(true)
    if (ids.length === 0) {
      toast.info(t('fbmBoard.presentNoFramesHint'))
    }
    try {
      await containerRef.current?.requestFullscreen?.()
    } catch {
      // fallback to fixed fullscreen overlay
    }
    setTimeout(() => focusSlide(0, ids), 120)
  }

  const exitPresentation = useCallback(async () => {
    setPresenting(false)
    if (typeof document !== 'undefined' && document.fullscreenElement) {
      try {
        await document.exitFullscreen()
      } catch {
        // ignore
      }
    }
  }, [])

  useEffect(() => {
    if (!presenting) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        void exitPresentation()
      } else if (e.key === 'ArrowRight' || e.key === ' ') {
        e.preventDefault()
        setSlideIdx((prev) => {
          const next = Math.min(Math.max(0, frameIds.length - 1), prev + 1)
          focusSlide(next, frameIds)
          return next
        })
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault()
        setSlideIdx((prev) => {
          const next = Math.max(0, prev - 1)
          focusSlide(next, frameIds)
          return next
        })
      }
    }
    const onFsChange = () => {
      if (!document.fullscreenElement) {
        setPresenting(false)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    document.addEventListener('fullscreenchange', onFsChange)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('fullscreenchange', onFsChange)
    }
  }, [exitPresentation, focusSlide, frameIds, presenting])

  const langCode = mapLocaleToExcalidrawLang(i18n.language)

  if (contentQuery.isLoading || !initialData) {
    return (
      <div className="flex h-[72vh] flex-col items-center justify-center gap-2 rounded-2xl border bg-card">
        <Loader2 className="size-6 animate-spin text-primary" />
        <span className="text-xs text-muted-foreground">{t('fbmBoard.loading')}</span>
      </div>
    )
  }

  return (
    <div
      ref={containerRef}
      className={cn(
        'flex flex-col overflow-hidden rounded-2xl border bg-background shadow-xs',
        presenting ? 'fixed inset-0 z-50 h-dvh w-screen rounded-none border-0' : 'h-[calc(100dvh-9rem)] min-h-[560px]',
      )}
      data-testid="excalidraw-board-view"
    >
      {/* Top Whiteboard Controls Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-card/80 px-3.5 py-2">
        <div className="flex items-center gap-2">
          <span className="truncate text-xs font-semibold text-foreground">
            {node.name.replace(/\.(kboard|excalidraw)$/i, '')}
          </span>
          {readOnly && <Badge variant="secondary">{t('fbmBoard.readOnlyBadge')}</Badge>}
          {!readOnly && (
            <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
              {saving ? (
                <>
                  <Loader2 className="size-3 animate-spin" />
                  {t('fbmBoard.saving')}
                </>
              ) : dirty ? (
                t('fbmBoard.unsaved')
              ) : (
                <>
                  <Check className="size-3 text-emerald-600" />
                  {t('fbmBoard.saved')}
                </>
              )}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {presenting ? (
            <>
              <Badge variant="outline" className="tabular-nums text-xs">
                {t('fbmBoard.presentSlide', {
                  current: frameIds.length > 0 ? slideIdx + 1 : 1,
                  total: Math.max(1, frameIds.length),
                })}
              </Badge>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 px-2 text-xs"
                disabled={slideIdx <= 0}
                onClick={() => {
                  const next = Math.max(0, slideIdx - 1)
                  setSlideIdx(next)
                  focusSlide(next, frameIds)
                }}
              >
                <ChevronLeft className="size-3.5" />
                {t('fbmBoard.presentPrev')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 px-2 text-xs"
                disabled={slideIdx >= Math.max(0, frameIds.length - 1)}
                onClick={() => {
                  const next = Math.min(Math.max(0, frameIds.length - 1), slideIdx + 1)
                  setSlideIdx(next)
                  focusSlide(next, frameIds)
                }}
              >
                {t('fbmBoard.presentNext')}
                <ChevronRight className="size-3.5" />
              </Button>
              <Button
                type="button"
                variant="default"
                size="sm"
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={() => void exitPresentation()}
              >
                <Minimize2 className="size-3.5" />
                {t('fbmBoard.exitPresent')}
              </Button>
            </>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={() => void handleExportSvg()}
              >
                <Download className="size-3.5" />
                {t('fbmBoard.exportSvg')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={() => void handleExportPng()}
              >
                <ImageIcon className="size-3.5" />
                {t('fbmBoard.exportPng')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={() => void enterPresentation()}
              >
                <Presentation className="size-3.5" />
                <Maximize2 className="hidden size-3 sm:inline" />
                {t('fbmBoard.present')}
              </Button>
              {!readOnly && (
                <Button
                  type="button"
                  size="sm"
                  className="h-7 gap-1 px-2.5 text-xs"
                  disabled={saving}
                  onClick={() => void persistScene(true)}
                >
                  {saving ? (
                    <Loader2 className="size-3.5 animate-spin" />
                  ) : (
                    <Save className="size-3.5" />
                  )}
                  {t('fbmBoard.saveSnapshot')}
                </Button>
              )}
            </>
          )}
        </div>
      </div>

      {/* Inline Version Conflict Banner */}
      {conflictPayload && (
        <div
          className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-destructive/30 bg-destructive/5 px-3.5 py-2 text-xs"
          data-testid="excalidraw-conflict-banner"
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

      {/* Excalidraw Stage */}
      <div className="relative min-h-0 flex-1 overflow-hidden isolate [contain:layout_style]">
        <Excalidraw
          key={node.nodeId}
          excalidrawAPI={handleExcalidrawAPI}
          initialData={initialData}
          onChange={handleSceneChange}
          langCode={langCode}
          theme={isDark ? 'dark' : 'light'}
          viewModeEnabled={readOnly || presenting}
          zenModeEnabled={presenting}
          UIOptions={uiOptions}
        />
      </div>
    </div>
  )
}
