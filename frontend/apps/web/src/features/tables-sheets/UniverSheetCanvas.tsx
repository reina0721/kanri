'use client'

import './i18n'

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import Papa from 'papaparse'
import { createUniver, LocaleType, mergeLocales, type IWorkbookData } from '@univerjs/presets'
import { UniverSheetsCorePreset } from '@univerjs/preset-sheets-core'
import '@univerjs/preset-sheets-core/lib/index.css'
import {
  AlertTriangle,
  Check,
  ChevronDown,
  Download,
  FileSpreadsheet,
  Loader2,
  RefreshCw,
  Save,
  Table2,
  Upload,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import {
  getNodeSaveCoordinator,
  subscribeExternalNodeVersion,
  syncCanonicalNodeCaches,
  type EditorConflictPolicy,
  type SaveConflictPayload,
} from '@/lib/sync/saveCoordinator'
import { mergeUniverWorkbook3Way, type Merge3WayResult } from '@/lib/sync/suiteMergers'
import { usePaneSaveShortcut } from '@/lib/sync/usePaneSaveShortcut'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { importBitableSpreadsheet } from './api'
import { decodeXlsxBuffer, encodeSheetsToXlsxBlob, type ParsedSheetMatrix } from './xlsxCodec'

export interface UniverSheetViewProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
  onConvertedToBase?: (created: SpaceNode) => void
}

interface LegacySheetTab {
  id?: string
  name?: string
  rows?: string[][]
  cellData?: Record<string, unknown>
}

interface ResolvedUniverLocale {
  localeType: LocaleType
  bundle: Record<string, unknown>
}

async function loadUniverLocale(lang: string): Promise<ResolvedUniverLocale> {
  const lower = (lang || 'zh-Hans').toLowerCase()
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk')) {
    const mod = await import('@univerjs/preset-sheets-core/locales/zh-TW')
    return { localeType: LocaleType.ZH_TW, bundle: (mod.default ?? mod) as Record<string, unknown> }
  }
  if (lower.startsWith('zh')) {
    const mod = await import('@univerjs/preset-sheets-core/locales/zh-CN')
    return { localeType: LocaleType.ZH_CN, bundle: (mod.default ?? mod) as Record<string, unknown> }
  }
  if (lower.startsWith('ja')) {
    const mod = await import('@univerjs/preset-sheets-core/locales/ja-JP')
    return { localeType: LocaleType.JA_JP, bundle: (mod.default ?? mod) as Record<string, unknown> }
  }
  if (lower.startsWith('ko')) {
    const mod = await import('@univerjs/preset-sheets-core/locales/ko-KR')
    return { localeType: LocaleType.KO_KR, bundle: (mod.default ?? mod) as Record<string, unknown> }
  }
  const mod = await import('@univerjs/preset-sheets-core/locales/en-US')
  return { localeType: LocaleType.EN_US, bundle: (mod.default ?? mod) as Record<string, unknown> }
}

function defaultUniverWorkbook(title: string): Partial<IWorkbookData> {
  return {
    id: 'kanri-workbook',
    name: title,
    sheetOrder: ['sheet-01'],
    sheets: {
      'sheet-01': {
        id: 'sheet-01',
        name: 'Sheet1',
        rowCount: 100,
        columnCount: 26,
        cellData: {},
      },
    },
  }
}

function matrixToCellData(rows: Array<Array<string | number>>) {
  const cellData: Record<number, Record<number, { v?: string | number; f?: string }>> = {}
  rows.forEach((row, rIdx) => {
    const rowMap: Record<number, { v?: string | number; f?: string }> = {}
    row.forEach((val, cIdx) => {
      if (val === '' || val === null || val === undefined) return
      if (typeof val === 'string' && val.startsWith('=')) {
        rowMap[cIdx] = { f: val }
      } else if (typeof val === 'number' && Number.isFinite(val)) {
        rowMap[cIdx] = { v: val }
      } else {
        const s = String(val)
        const num = Number(s)
        rowMap[cIdx] = s.trim() !== '' && Number.isFinite(num) ? { v: num } : { v: s }
      }
    })
    if (Object.keys(rowMap).length > 0) cellData[rIdx] = rowMap
  })
  return cellData
}

function parseToUniverWorkbook(rawText: string, fallbackName: string): Partial<IWorkbookData> {
  const trimmed = rawText.trim()
  if (!trimmed) return defaultUniverWorkbook(fallbackName)
  try {
    const parsed = JSON.parse(trimmed) as Record<string, unknown>
    if (parsed && typeof parsed === 'object') {
      // Standard Kanri Univer format
      if (parsed.format === 'kanri.univer.v1' && parsed.workbook && typeof parsed.workbook === 'object') {
        return parsed.workbook as Partial<IWorkbookData>
      }
      // Legacy kanri.sheet.v1 OR UnifiedCreateMenu { version: 1, sheets: [...] }
      if (Array.isArray(parsed.sheets) && parsed.sheets.length > 0) {
        const legacyTabs = parsed.sheets as LegacySheetTab[]
        const sheetOrder: string[] = []
        const sheets: Record<string, Record<string, unknown>> = {}
        legacyTabs.forEach((tab, idx) => {
          const sid = tab.id || `sheet-${idx + 1}`
          sheetOrder.push(sid)
          const cellData = Array.isArray(tab.rows)
            ? matrixToCellData(tab.rows)
            : (tab.cellData ?? {})
          sheets[sid] = {
            id: sid,
            name: tab.name || `Sheet${idx + 1}`,
            rowCount: Math.max(100, (tab.rows?.length ?? 0) + 30),
            columnCount: Math.max(26, (tab.rows?.[0]?.length ?? 0) + 10),
            cellData,
          }
        })
        return {
          id: 'kanri-workbook',
          name: fallbackName,
          sheetOrder,
          sheets: sheets as unknown as IWorkbookData['sheets'],
        }
      }
      // Raw IWorkbookData directly
      if (Array.isArray(parsed.sheetOrder) && parsed.sheets && typeof parsed.sheets === 'object') {
        return parsed as unknown as Partial<IWorkbookData>
      }
    }
  } catch {
    // fallback to empty workbook
  }
  return defaultUniverWorkbook(fallbackName)
}

function readNodeVersion(n: SpaceNode): number | undefined {
  const raw = n as SpaceNode & { currentVersionNo?: number }
  return raw.currentVersionNo ?? raw.versionNo
}

interface ExtractedSheetMatrix extends ParsedSheetMatrix {
  sheetId: string
}

function extractWorkbookMatrices(snapshot: IWorkbookData): ExtractedSheetMatrix[] {
  const order = snapshot.sheetOrder ?? Object.keys(snapshot.sheets ?? {})
  return order.map((sheetId, idx) => {
    const sheet = snapshot.sheets?.[sheetId]
    const cellData = (sheet?.cellData ?? {}) as Record<
      string,
      Record<string, { v?: unknown; f?: string }>
    >
    const rowKeys = Object.keys(cellData).map(Number).filter(Number.isFinite)
    const maxRow = rowKeys.length > 0 ? Math.max(...rowKeys) : -1
    let maxCol = -1
    for (const rk of rowKeys) {
      const colKeys = Object.keys(cellData[String(rk)] ?? {}).map(Number).filter(Number.isFinite)
      if (colKeys.length > 0) maxCol = Math.max(maxCol, ...colKeys)
    }
    const rows: Array<Array<string | number>> = []
    for (let r = 0; r <= maxRow; r += 1) {
      const rowObj = cellData[String(r)] ?? {}
      const row: Array<string | number> = []
      for (let c = 0; c <= maxCol; c += 1) {
        const cell = rowObj[String(c)]
        if (!cell) {
          row.push('')
        } else if (cell.v !== undefined && cell.v !== null) {
          row.push(typeof cell.v === 'number' ? cell.v : String(cell.v))
        } else if (cell.f) {
          row.push(cell.f)
        } else {
          row.push('')
        }
      }
      rows.push(row)
    }
    return { sheetId, sheetName: sheet?.name || `Sheet${idx + 1}`, rows }
  })
}

function resolveActiveSheetMatrix(
  wb: { save: () => unknown; getActiveSheet?: () => { getSheetId?: () => string } | null },
): ExtractedSheetMatrix | undefined {
  const matrices = extractWorkbookMatrices(wb.save() as IWorkbookData)
  const activeSheetId = wb.getActiveSheet?.()?.getSheetId?.()
  if (activeSheetId) {
    const matched = matrices.find((m) => m.sheetId === activeSheetId)
    if (matched) return matched
  }
  return matrices[0]
}

function serializeWorkbookSnapshot(wb: { save: () => unknown }): string {
  return JSON.stringify({
    format: 'kanri.univer.v1',
    workbook: wb.save(),
  })
}

function mergeUniverEnvelope3Way(
  basePayload: string,
  localPayload: string,
  remotePayload: string,
  fallbackName: string,
): Merge3WayResult<string> {
  const bWb = parseToUniverWorkbook(basePayload, fallbackName)
  const lWb = parseToUniverWorkbook(localPayload, fallbackName)
  const rWb = parseToUniverWorkbook(remotePayload, fallbackName)
  const res = mergeUniverWorkbook3Way(
    JSON.stringify(bWb),
    JSON.stringify(lWb),
    JSON.stringify(rWb),
  )
  try {
    const mergedWb = JSON.parse(res.merged) as unknown
    return {
      ...res,
      merged: JSON.stringify({
        format: 'kanri.univer.v1',
        workbook: mergedWb,
      }),
    }
  } catch {
    return res
  }
}

type EditableWorkbook = {
  save: () => unknown
  endEditingAsync?: (save?: boolean) => Promise<boolean>
  isCellEditing?: () => boolean
  getActiveSheet?: () => { getSheetId?: () => string } | null
}

function waitForNextFrame(): Promise<void> {
  return new Promise((resolve) => {
    if (typeof window !== 'undefined' && typeof window.requestAnimationFrame === 'function') {
      window.requestAnimationFrame(() => resolve())
    } else {
      setTimeout(resolve, 16)
    }
  })
}

function resolveEffectiveDark(themeMode: string): boolean {
  if (typeof document !== 'undefined' && document.documentElement.classList.contains('dark')) {
    return true
  }
  if (themeMode === 'dark') return true
  if (themeMode === 'light') return false
  if (typeof window !== 'undefined') {
    return Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches)
  }
  return false
}

export default function UniverSheetCanvas({
  spaceId,
  node,
  readOnly,
  onConvertedToBase,
}: UniverSheetViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)

  const autoSaveDebounceMs = siteConfig?.portal?.editorAutoSaveDebounceMs ?? 1500
  const conflictPolicy =
    (siteConfig?.portal?.editorConflictPolicy as EditorConflictPolicy | undefined) ??
    'auto_merge_clean'
  const maxTransientRetries = siteConfig?.portal?.editorMaxTransientSaveRetries ?? 2

  const canEdit = useMemo(() => {
    if (readOnly) return false
    if (!node.effectiveCapabilities || node.effectiveCapabilities.length === 0) return true
    return (
      node.effectiveCapabilities.includes('edit') ||
      node.effectiveCapabilities.includes('write') ||
      node.effectiveCapabilities.includes('*')
    )
  }, [readOnly, node.effectiveCapabilities])

  const nodeVersion = readNodeVersion(node)
  const containerRef = useRef<HTMLDivElement | null>(null)
  const mountRef = useRef<HTMLDivElement | null>(null)
  const importInputRef = useRef<HTMLInputElement | null>(null)
  const univerApiRef = useRef<ReturnType<typeof createUniver>['univerAPI'] | null>(null)
  const nodeNameRef = useRef(node.name)
  nodeNameRef.current = node.name
  const applyingRemoteRef = useRef(false)
  const isComposingRef = useRef(false)
  const pendingRemoteOpsRef = useRef<Array<{ id: string; params?: unknown }>>([])
  const autoSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const autoSaveDeferredRef = useRef(false)
  const lastSavedPayloadRef = useRef<string | null>(null)
  const baseSnapshotRef = useRef<string | null>(null)
  const versionNoRef = useRef<number | undefined>(nodeVersion)
  const savingRef = useRef(false)
  const mountedRef = useRef(true)

  const [loading, setLoading] = useState(true)
  const [saveState, setSaveState] = useState<'saved' | 'unsaved' | 'saving' | 'conflict'>('saved')
  const saveStateRef = useRef<'saved' | 'unsaved' | 'saving' | 'conflict'>('saved')
  saveStateRef.current = saveState
  const [conflictPayload, setConflictPayload] = useState<SaveConflictPayload<string> | null>(null)
  const [convertingBase, setConvertingBase] = useState(false)

  // Commit any active Univer cell editor cleanly so SetRangeValuesMutation flushes before wb.save()
  const commitActiveCellEdit = useCallback(async (wb: EditableWorkbook | null | undefined) => {
    if (!wb) return
    const wasEditing = typeof wb.isCellEditing === 'function' ? wb.isCellEditing() : false
    let attemptedCommit = false

    if (typeof wb.endEditingAsync === 'function' && (wasEditing || typeof wb.isCellEditing !== 'function')) {
      attemptedCommit = true
      try {
        await wb.endEditingAsync(true)
      } catch {
        // fall through to DOM blur/Enter fallback below
      }
    }

    // Fallback: if cell editor is still open or endEditingAsync was unavailable, dispatch Enter + blur
    const stillEditing = typeof wb.isCellEditing === 'function' ? wb.isCellEditing() : false
    if ((stillEditing || (!attemptedCommit && typeof document !== 'undefined')) && typeof document !== 'undefined') {
      const activeEl = document.activeElement as HTMLElement | null
      if (activeEl && mountRef.current?.contains(activeEl)) {
        attemptedCommit = true
        try {
          activeEl.dispatchEvent(
            new KeyboardEvent('keydown', {
              key: 'Enter',
              code: 'Enter',
              keyCode: 13,
              which: 13,
              bubbles: true,
              cancelable: true,
            }),
          )
          activeEl.blur()
        } catch {
          // ignore synthetic event errors
        }
      }
    }

    if (wasEditing || attemptedCommit) {
      await Promise.resolve()
      await waitForNextFrame()
    }
  }, [])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  useEffect(() => {
    versionNoRef.current = nodeVersion
    setConflictPayload(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [node.nodeId])

  const applyWorkbookSnapshot = useCallback((rawPayload: string) => {
    const api = univerApiRef.current
    if (!api) return
    const fallbackName = nodeNameRef.current.replace(/\.ksheet$/i, '')
    const parsed = parseToUniverWorkbook(rawPayload, fallbackName)
    applyingRemoteRef.current = true
    try {
      api.createWorkbook(parsed)
    } finally {
      applyingRemoteRef.current = false
    }
  }, [])

  // Subscribe to external node version updates: fast-forward cleanly only when local state is clean
  useEffect(() => {
    return subscribeExternalNodeVersion(spaceId, node.nodeId, (evt) => {
      const currentVer = versionNoRef.current ?? 0
      if (evt.versionNo <= currentVer) return
      if (saveStateRef.current !== 'saved' || savingRef.current) return
      void (async () => {
        try {
          const res = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
          if (!mountedRef.current || saveStateRef.current !== 'saved' || savingRef.current) return
          const nextVer = res.currentVersionNo ?? res.versionNo ?? evt.versionNo
          if (nextVer <= (versionNoRef.current ?? 0)) return
          const raw = res.content ?? ''
          applyWorkbookSnapshot(raw)
          const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | null | undefined
          const canonicalPayload = wb ? serializeWorkbookSnapshot(wb) : raw
          versionNoRef.current = nextVer
          baseSnapshotRef.current = canonicalPayload
          lastSavedPayloadRef.current = canonicalPayload
          getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, canonicalPayload)
          syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
            currentVersionNo: nextVer,
            versionNo: nextVer,
            content: canonicalPayload,
          })
          toast.info(t('occ.remoteUpdated', { version: nextVer }))
        } catch {
          // ignore transient reload errors
        }
      })()
    })
  }, [applyWorkbookSnapshot, node.nodeId, queryClient, spaceId, t])

  // Persist current Univer workbook snapshot back to node content via SaveCoordinator
  const persistWorkbook = useCallback(
    async (silent = false, options?: { forceBaseVersionNo?: number }) => {
      if (!canEdit) return
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      if (silent && saveStateRef.current === 'conflict' && !options?.forceBaseVersionNo) {
        return
      }
      const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | null | undefined
      if (!wb) return

      // Never interrupt active cell typing on background auto-save; defer until SheetEditEnded
      if (silent && wb.isCellEditing?.()) {
        autoSaveDeferredRef.current = true
        return
      }

      savingRef.current = true
      setSaveState('saving')
      try {
        // On explicit Save (button click or Ctrl/Cmd+S), commit active cell edit BEFORE wb.save()
        if (!silent) {
          await commitActiveCellEdit(wb)
          if (autoSaveTimerRef.current) {
            clearTimeout(autoSaveTimerRef.current)
            autoSaveTimerRef.current = null
          }
          autoSaveDeferredRef.current = false
        }

        const payload = serializeWorkbookSnapshot(wb)
        if (!options?.forceBaseVersionNo && payload === lastSavedPayloadRef.current) {
          if (mountedRef.current) {
            setSaveState('saved')
          }
          if (!silent) {
            toast.success(t('tablesSheets.sheet.saved'))
          }
          return
        }

        const coordinator = getNodeSaveCoordinator<string>(spaceId, node.nodeId)
        const effectiveBaseVersion = options?.forceBaseVersionNo ?? versionNoRef.current
        const effectiveBaseSnapshot =
          baseSnapshotRef.current ?? lastSavedPayloadRef.current ?? payload
        if (options?.forceBaseVersionNo !== undefined) {
          coordinator.seedState(options.forceBaseVersionNo, effectiveBaseSnapshot)
        }

        await coordinator.requestSave({
          snapshot: payload,
          baseVersionNo: effectiveBaseVersion,
          baseSnapshot: effectiveBaseSnapshot,
          conflictPolicy: options?.forceBaseVersionNo ? 'prompt_always' : conflictPolicy,
          maxTransientRetries,
          commit: async ({ snapshot, baseVersionNo, idempotencyKey }) => {
            const updated = await nodesAPI.updateFileContent(spaceId, node.nodeId, {
              content: snapshot,
              baseVersionNo,
              idempotencyKey,
              mimeType: 'application/vnd.kanri.sheet+json',
              changeNote: silent ? 'Auto-saved spreadsheet workbook' : 'Saved spreadsheet workbook',
            })
            const nextVersion =
              readNodeVersion(updated) ??
              (baseVersionNo !== undefined ? baseVersionNo + 1 : 2)
            return {
              versionNo: nextVersion,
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
          merger: (base, local, remote) =>
            mergeUniverEnvelope3Way(
              base,
              local,
              remote,
              nodeNameRef.current.replace(/\.ksheet$/i, ''),
            ),
          onSaved: (res, savedSnapshot) => {
            versionNoRef.current = res.versionNo
            lastSavedPayloadRef.current = savedSnapshot
            baseSnapshotRef.current = savedSnapshot
            syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
              currentVersionNo: res.versionNo,
              versionNo: res.versionNo,
              updatedAt: res.updatedAt,
              sizeBytes: res.sizeBytes,
              blobHash: res.blobHash,
              content: savedSnapshot,
            })
            if (mountedRef.current) {
              setConflictPayload(null)
              setSaveState('saved')
            }
            if (options?.forceBaseVersionNo !== undefined) {
              toast.success(t('occ.overwrittenToast'))
            } else if (!silent) {
              toast.success(t('tablesSheets.sheet.saved'))
            }
          },
          onAutoMerged: (mergedJson, newVer, autoMergedCount) => {
            applyWorkbookSnapshot(mergedJson)
            versionNoRef.current = newVer
            lastSavedPayloadRef.current = mergedJson
            baseSnapshotRef.current = mergedJson
            syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
              currentVersionNo: newVer,
              versionNo: newVer,
              content: mergedJson,
            })
            if (mountedRef.current) {
              setConflictPayload(null)
              setSaveState('saved')
            }
            toast.info(t('occ.autoMerged', { count: autoMergedCount }))
          },
          onConflict: (conflict) => {
            if (autoSaveTimerRef.current) {
              clearTimeout(autoSaveTimerRef.current)
              autoSaveTimerRef.current = null
            }
            if (mountedRef.current) {
              setConflictPayload(conflict)
              setSaveState('conflict')
            }
          },
          onError: (err) => {
            if (mountedRef.current) {
              setSaveState('unsaved')
            }
            toast.error(mapApiError(err).message)
          },
        })
      } finally {
        savingRef.current = false
      }
    },
    [
      applyWorkbookSnapshot,
      canEdit,
      commitActiveCellEdit,
      conflictPolicy,
      maxTransientRetries,
      node.nodeId,
      queryClient,
      spaceId,
      t,
    ],
  )

  const handleReloadLatest = useCallback(async () => {
    try {
      const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const raw = latest.content ?? ''
      const nextVer = latest.currentVersionNo ?? latest.versionNo ?? conflictPayload?.remoteVersionNo
      applyWorkbookSnapshot(raw)
      const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | null | undefined
      const canonical = wb ? serializeWorkbookSnapshot(wb) : raw
      if (nextVer !== undefined) {
        versionNoRef.current = nextVer
      }
      baseSnapshotRef.current = canonical
      lastSavedPayloadRef.current = canonical
      getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, canonical)
      syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
        currentVersionNo: nextVer,
        versionNo: nextVer,
        content: canonical,
      })
      if (mountedRef.current) {
        setConflictPayload(null)
        setSaveState('saved')
      }
      toast.success(t('occ.reloadedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }, [applyWorkbookSnapshot, conflictPayload?.remoteVersionNo, node.nodeId, queryClient, spaceId, t])

  const handleForceOverwrite = useCallback(async () => {
    const targetVer = conflictPayload?.remoteVersionNo
    if (targetVer === undefined) {
      const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
      const ver = latest.currentVersionNo ?? latest.versionNo
      await persistWorkbook(false, { forceBaseVersionNo: ver })
      return
    }
    await persistWorkbook(false, { forceBaseVersionNo: targetVer })
  }, [conflictPayload?.remoteVersionNo, node.nodeId, persistWorkbook, spaceId])

  const scheduleAutoSave = useCallback(() => {
    if (!canEdit || saveStateRef.current === 'conflict') return
    setSaveState('unsaved')
    if (autoSaveTimerRef.current) clearTimeout(autoSaveTimerRef.current)
    autoSaveTimerRef.current = setTimeout(() => {
      autoSaveTimerRef.current = null
      if (saveStateRef.current === 'conflict') return
      if (isComposingRef.current) {
        // Defer saving until CJK IME composition finishes
        scheduleAutoSave()
        return
      }
      const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | null | undefined
      if (wb?.isCellEditing?.()) {
        // Defer auto-save while a cell editor is open so we never burn versions or drop edits
        autoSaveDeferredRef.current = true
        return
      }
      void persistWorkbook(true)
    }, autoSaveDebounceMs)
  }, [autoSaveDebounceMs, canEdit, persistWorkbook])

  // Apply queued incremental remote commands cleanly (never calls createWorkbook!)
  const flushRemoteOps = useCallback(() => {
    const api = univerApiRef.current as
      | (ReturnType<typeof createUniver>['univerAPI'] & {
          executeCommand?: (id: string, params?: unknown) => Promise<boolean> | boolean
        })
      | null
    if (!api?.executeCommand || isComposingRef.current) return
    const queued = pendingRemoteOpsRef.current.splice(0)
    if (queued.length === 0) return
    applyingRemoteRef.current = true
    try {
      for (const op of queued) {
        void api.executeCommand(op.id, op.params)
      }
    } finally {
      applyingRemoteRef.current = false
    }
  }, [])

  // Boot Univer instance dynamically with active 5-locale pack and darkMode
  useEffect(() => {
    let cancelled = false
    let disposed = false
    let hostEl: HTMLDivElement | null = null
    let univerInstance: ReturnType<typeof createUniver>['univer'] | null = null

    const deferDispose = () => {
      if (hostEl) {
        hostEl.remove()
        hostEl = null
      }
      if (!univerInstance || disposed) return
      disposed = true
      const instance = univerInstance
      univerInstance = null
      setTimeout(() => {
        try {
          instance.dispose()
        } catch {
          // ignore cleanup errors
        }
      }, 0)
    }

    async function boot() {
      setLoading(true)
      let rawText: string
      try {
        const res = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
        rawText = res.content ?? ''
        const loadedVer = res.currentVersionNo ?? res.versionNo
        if (loadedVer !== undefined) versionNoRef.current = loadedVer
      } catch {
        rawText = ''
      }
      if (cancelled || !mountRef.current) return

      const resolvedLocale = await loadUniverLocale(i18n.language)
      if (cancelled || !mountRef.current) return

      // Mount Univer into a dedicated child container so cleanup can detach it synchronously
      // and defer Univer's internal React root unmount outside React 19's render/commit phase.
      hostEl = document.createElement('div')
      hostEl.className = 'size-full'
      mountRef.current.replaceChildren(hostEl)

      const isDark = resolveEffectiveDark(themeMode)
      const { univer, univerAPI } = createUniver({
        locale: resolvedLocale.localeType,
        locales: {
          [resolvedLocale.localeType]: mergeLocales(resolvedLocale.bundle),
        },
        darkMode: isDark,
        presets: [
          UniverSheetsCorePreset({
            container: hostEl,
          }),
        ],
      })

      univerInstance = univer
      univerApiRef.current = univerAPI

      const initialData = parseToUniverWorkbook(rawText, nodeNameRef.current.replace(/\.ksheet$/i, ''))
      univerAPI.createWorkbook(initialData)
      const createdWb = univerAPI.getActiveWorkbook() as EditableWorkbook | null | undefined
      const initialPayload = createdWb ? serializeWorkbookSnapshot(createdWb) : null
      lastSavedPayloadRef.current = initialPayload
      baseSnapshotRef.current = initialPayload
      if (initialPayload !== null) {
        getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(
          versionNoRef.current,
          initialPayload,
        )
      }
      autoSaveDeferredRef.current = false
      setConflictPayload(null)
      setSaveState('saved')
      setLoading(false)

      // Listen for real spreadsheet workbook mutations (NOT doc.mutation.* keystrokes in cell editor)
      const evtApi = univerAPI as unknown as {
        addEvent?: (
          event: unknown,
          cb: (params: { id?: string; params?: unknown; isConfirm?: boolean }) => void,
        ) => { dispose?: () => void }
        Event?: {
          CommandExecuted?: unknown
          SheetEditChanging?: unknown
          SheetEditEnded?: unknown
        }
      }
      if (evtApi.addEvent && evtApi.Event?.CommandExecuted) {
        evtApi.addEvent(evtApi.Event.CommandExecuted, (cmd) => {
          if (applyingRemoteRef.current || !cmd?.id) return
          const id = String(cmd.id)
          if (id.startsWith('sheet.mutation.') && id !== 'sheet.mutation.empty') {
            scheduleAutoSave()
          }
        })
      }
      if (evtApi.addEvent && evtApi.Event?.SheetEditChanging) {
        evtApi.addEvent(evtApi.Event.SheetEditChanging, () => {
          if (applyingRemoteRef.current || !canEdit) return
          setSaveState('unsaved')
        })
      }
      if (evtApi.addEvent && evtApi.Event?.SheetEditEnded) {
        evtApi.addEvent(evtApi.Event.SheetEditEnded, (params) => {
          if (applyingRemoteRef.current || !canEdit) return
          if (autoSaveDeferredRef.current) {
            autoSaveDeferredRef.current = false
            scheduleAutoSave()
            return
          }
          if (params?.isConfirm === false) {
            const activeWb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | null | undefined
            if (activeWb && serializeWorkbookSnapshot(activeWb) === lastSavedPayloadRef.current) {
              setSaveState('saved')
            }
          }
        })
      }
    }

    void boot()

    return () => {
      cancelled = true
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      autoSaveDeferredRef.current = false
      univerApiRef.current = null
      deferDispose()
    }
    // Note: themeMode is synced live via toggleDarkMode and node.name is read via nodeNameRef
    // so toggling dark/light mode or renaming the file NEVER tears down the workbook!
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [spaceId, node.nodeId, i18n.language])

  // Live darkMode sync with workspace theme store + <html class="dark"> observer (zero workbook reload!)
  useEffect(() => {
    const syncDark = () => {
      const api = univerApiRef.current as
        | (ReturnType<typeof createUniver>['univerAPI'] & {
            toggleDarkMode?: (dark: boolean) => void
          })
        | null
      if (!api?.toggleDarkMode) return
      api.toggleDarkMode(resolveEffectiveDark(themeMode))
    }
    syncDark()
    if (typeof MutationObserver === 'undefined' || typeof document === 'undefined') return
    const observer = new MutationObserver(syncDark)
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
    return () => observer.disconnect()
  }, [themeMode])

  // Track CJK IME composition state on mount container to guard auto-save & incremental remote ops
  useEffect(() => {
    const el = mountRef.current
    if (!el) return
    const onStart = () => {
      isComposingRef.current = true
    }
    const onEnd = () => {
      isComposingRef.current = false
      flushRemoteOps()
    }
    el.addEventListener('compositionstart', onStart, true)
    el.addEventListener('compositionend', onEnd, true)
    return () => {
      el.removeEventListener('compositionstart', onStart, true)
      el.removeEventListener('compositionend', onEnd, true)
    }
  }, [flushRemoteOps])

  // Incremental remote command listener (never calls createWorkbook while user is typing!)
  useEffect(() => {
    return realtimeClient.subscribe((msg) => {
      if (msg.nodeId !== node.nodeId) return
      if (msg.type === 'sheet.command' && typeof msg.payload?.id === 'string') {
        pendingRemoteOpsRef.current.push({
          id: msg.payload.id,
          params: msg.payload.params,
        })
        if (!isComposingRef.current) {
          flushRemoteOps()
        }
      }
    })
  }, [node.nodeId, flushRemoteOps])

  // Warn before closing/reloading tab while uncommitted edits exist
  useEffect(() => {
    if (!canEdit || (saveState !== 'unsaved' && saveState !== 'conflict')) return
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [canEdit, saveState])

  // Focus-scoped Ctrl/Cmd+S save shortcut (safe across Split View & Side Peek)
  usePaneSaveShortcut(
    containerRef,
    () => {
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      void persistWorkbook(false)
    },
    canEdit,
  )

  // Export CSV (active sheet tab)
  const handleExportCsv = useCallback(async () => {
    const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | undefined
    if (!wb) return
    await commitActiveCellEdit(wb)
    const active = resolveActiveSheetMatrix(wb)
    const csv = Papa.unparse(active?.rows ?? [])
    const blob = new Blob(['\uFEFF' + csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${node.name.replace(/\.ksheet$/i, '')}.csv`
    a.click()
    URL.revokeObjectURL(url)
    toast.success(t('tablesSheets.sheet.exportSuccess'))
  }, [commitActiveCellEdit, node.name, t])

  // Export XLSX (valid OOXML zip via fflate)
  const handleExportXlsx = useCallback(async () => {
    const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | undefined
    if (!wb) return
    await commitActiveCellEdit(wb)
    const matrices = extractWorkbookMatrices(wb.save() as IWorkbookData)
    const blob = encodeSheetsToXlsxBlob(matrices)
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${node.name.replace(/\.ksheet$/i, '')}.xlsx`
    a.click()
    URL.revokeObjectURL(url)
    toast.success(t('tablesSheets.sheet.exportSuccess'))
  }, [commitActiveCellEdit, node.name, t])

  // Import CSV / XLSX into a new sheet tab in the active workbook
  const handleImportFile = useCallback(
    async (file: File | null) => {
      if (!file || !canEdit) return
      const wb = univerApiRef.current?.getActiveWorkbook() as
        | {
            insertSheet?: (
              sheetName: string,
              rows: number,
              cols: number,
            ) => {
              getRange?: (r: number, c: number, numR: number, numC: number) => {
                setValues?: (vals: unknown[][]) => void
              }
            }
            save: () => IWorkbookData
          }
        | undefined
      if (!wb) return

      try {
        let matrix: ParsedSheetMatrix
        if (file.name.toLowerCase().endsWith('.xlsx')) {
          const buf = await file.arrayBuffer()
          matrix = decodeXlsxBuffer(buf, file.name.replace(/\.xlsx$/i, ''))
        } else {
          const text = await file.text()
          const parsed = Papa.parse<string[]>(text, { skipEmptyLines: false })
          matrix = {
            sheetName: file.name.replace(/\.csv$/i, '') || 'Import',
            rows: parsed.data ?? [],
          }
        }

        if (matrix.rows.length === 0) {
          toast.error(t('tablesSheets.sheet.emptySheetWarning'))
          return
        }

        const numRows = Math.max(1, matrix.rows.length)
        const numCols = Math.max(1, ...matrix.rows.map((r) => r.length))
        const normalizedRows = matrix.rows.map((r) => {
          const padded = [...r]
          while (padded.length < numCols) padded.push('')
          return padded
        })

        // Insert a new tab incrementally (never destroys existing user tabs)
        const uniqueTabName = `${matrix.sheetName.slice(0, 22)}_${Date.now().toString(36).slice(-3)}`
        if (wb.insertSheet) {
          const newSheet = wb.insertSheet(uniqueTabName, Math.max(100, numRows + 20), Math.max(26, numCols + 5))
          newSheet?.getRange?.(0, 0, numRows, numCols)?.setValues?.(normalizedRows)
          scheduleAutoSave()
        } else {
          // Fallback: save merged workbook JSON & reload
          const current = wb.save()
          const sid = `sheet-${Date.now().toString(36)}`
          const merged: Partial<IWorkbookData> = {
            ...current,
            sheetOrder: [...(current.sheetOrder ?? []), sid],
            sheets: {
              ...(current.sheets ?? {}),
              [sid]: {
                id: sid,
                name: uniqueTabName,
                rowCount: Math.max(100, numRows + 20),
                columnCount: Math.max(26, numCols + 5),
                cellData: matrixToCellData(normalizedRows),
              },
            },
          }
          univerApiRef.current?.createWorkbook(merged)
          scheduleAutoSave()
        }

        toast.success(
          t('tablesSheets.sheet.importSuccess', {
            name: matrix.sheetName,
            rows: matrix.rows.length,
          }),
        )
      } catch (err) {
        toast.error(mapApiError(err).message)
      }
    },
    [canEdit, scheduleAutoSave, t],
  )

  // Convert active sheet -> sibling Kanri Base (.kbase) with backend type inference
  const handleConvertToBase = useCallback(async () => {
    if (convertingBase || !canEdit) return
    const wb = univerApiRef.current?.getActiveWorkbook() as EditableWorkbook | undefined
    if (!wb) return
    await commitActiveCellEdit(wb)
    const active = resolveActiveSheetMatrix(wb)
    const hasData = Boolean(
      active &&
        active.rows.length > 0 &&
        active.rows.some((r) => r.some((cell) => String(cell ?? '').trim() !== '')),
    )
    if (!active || !hasData) {
      toast.error(t('tablesSheets.sheet.emptySheetWarning'))
      return
    }

    setConvertingBase(true)
    let createdNodeId: string | null = null
    try {
      const baseName = `${node.name.replace(/\.ksheet$/i, '')}.kbase`
      const created = await nodesAPI.createFile(spaceId, {
        parentId: node.parentId || undefined,
        name: baseName,
        content: JSON.stringify({ version: 1, tables: [] }),
        mimeType: 'application/vnd.kanri.bitable+json',
        changeNote: `Converted from ${node.name}`,
      })
      createdNodeId = created.nodeId

      const csvText = Papa.unparse(active.rows)
      await importBitableSpreadsheet(spaceId, created.nodeId, {
        tableName: active.sheetName || 'Imported',
        fileName: `${active.sheetName || 'sheet'}.csv`,
        csvText,
      })

      toast.success(t('tablesSheets.sheet.convertedToBaseToast', { name: created.name }))
      if (onConvertedToBase) {
        onConvertedToBase(created)
      } else {
        router.push(`/s/${spaceId}/${created.nodeId}`)
      }
    } catch (err) {
      if (createdNodeId) {
        void nodesAPI.deleteNodeToTrash(spaceId, createdNodeId).catch(() => {})
      }
      toast.error(mapApiError(err).message)
    } finally {
      setConvertingBase(false)
    }
  }, [convertingBase, canEdit, commitActiveCellEdit, spaceId, node.name, node.parentId, onConvertedToBase, router, t])

  return (
    <div
      ref={containerRef}
      className="flex h-[calc(100vh-3.5rem)] min-h-[540px] flex-col overflow-hidden bg-background"
      data-testid="univer-spreadsheet-view"
    >
      <input
        ref={importInputRef}
        type="file"
        accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
        className="hidden"
        onChange={(e) => {
          void handleImportFile(e.target.files?.[0] ?? null)
          e.target.value = ''
        }}
      />

      {/* Compact Sheet Toolbar */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b bg-background px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <FileSpreadsheet className="size-4 shrink-0 text-emerald-600" />
          <span className="truncate text-sm font-semibold text-foreground">
            {node.name.replace(/\.ksheet$/i, '')}
          </span>
          {!canEdit ? (
            <Badge variant="secondary" className="text-[11px]">
              {t('tablesSheets.sheet.readOnlyNotice')}
            </Badge>
          ) : saveState === 'saving' ? (
            <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
              <Loader2 className="size-3 animate-spin" />
              {t('tablesSheets.sheet.saving')}
            </span>
          ) : saveState === 'conflict' ? (
            <Badge variant="destructive" className="gap-1 text-[11px]">
              <AlertTriangle className="size-3" />
              {t('occ.conflictBadge')}
            </Badge>
          ) : saveState === 'unsaved' ? (
            <Badge variant="outline" className="border-amber-500/40 text-[11px] text-amber-600 dark:text-amber-400">
              {t('tablesSheets.sheet.unsaved')}
            </Badge>
          ) : (
            <span className="inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400">
              <Check className="size-3.5" />
              {t('tablesSheets.sheet.saved')}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">

          {canEdit && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => importInputRef.current?.click()}
              className="h-8 gap-1.5 text-xs"
            >
              <Upload className="size-3.5" />
              <span className="hidden sm:inline">{t('tablesSheets.sheet.importFile')}</span>
            </Button>
          )}

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button type="button" size="sm" variant="outline" className="h-8 gap-1 text-xs">
                <Download className="size-3.5" />
                <span className="hidden sm:inline">{t('tablesSheets.toolbar.importExport')}</span>
                <ChevronDown className="size-3 opacity-60" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-48">
              <DropdownMenuItem onClick={() => void handleExportXlsx()}>
                <Download className="size-4 text-emerald-600" />
                <span>{t('tablesSheets.sheet.exportXlsx')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => void handleExportCsv()}>
                <Download className="size-4 text-muted-foreground" />
                <span>{t('tablesSheets.sheet.exportCsv')}</span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>

          {canEdit && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={convertingBase}
              onClick={() => void handleConvertToBase()}
              className="h-8 gap-1.5 text-xs"
              data-testid="sheet-convert-to-base-btn"
            >
              {convertingBase ? (
                <Loader2 className="size-3.5 animate-spin text-indigo-500" />
              ) : (
                <Table2 className="size-3.5 text-indigo-500" />
              )}
              <span className="hidden md:inline">
                {convertingBase
                  ? t('tablesSheets.sheet.converting')
                  : t('tablesSheets.sheet.convertToBase')}
              </span>
            </Button>
          )}

          {canEdit && (
            <Button
              type="button"
              size="sm"
              disabled={saveState === 'saving'}
              onClick={() => void persistWorkbook(false)}
              title={t('tablesSheets.sheet.saveShortcutHint')}
              className="h-8 gap-1.5 text-xs"
              data-testid="sheet-save-btn"
            >
              {saveState === 'saving' ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Save className="size-3.5" />
              )}
              <span>{t('tablesSheets.sheet.saveNow')}</span>
            </Button>
          )}
        </div>
      </div>

      {/* Inline Version Conflict Banner */}
      {conflictPayload && (
        <div
          className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-destructive/30 bg-destructive/5 px-3 py-2 text-xs"
          data-testid="univer-conflict-banner"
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

      {/* Univer Canvas Stage (CSS & stacking context isolated) */}
      <div className="relative isolate min-h-0 flex-1 overflow-hidden [contain:layout_style]">
        {loading && (
          <div className="absolute inset-0 z-20 flex flex-col items-center justify-center gap-2 bg-background/85 backdrop-blur-xs">
            <Loader2 className="size-6 animate-spin text-primary" />
            <p className="text-xs text-muted-foreground">{t('tablesSheets.sheet.loadingEngine')}</p>
          </div>
        )}
        <div ref={mountRef} className="size-full" />
      </div>
    </div>
  )
}
