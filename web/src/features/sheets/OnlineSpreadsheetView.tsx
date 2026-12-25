import { Button } from '@/components/ui/button'
import { BreadcrumbsBar } from '@/features/workspace/BreadcrumbsBar'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { BreadcrumbItem, Space, SpaceNode } from '@/lib/api/types'
import { hasCapability } from '@/lib/capabilities'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { createUniver, LocaleType, mergeLocales, type IWorkbookData } from '@univerjs/presets'
import { UniverSheetsCorePreset } from '@univerjs/preset-sheets-core'
import UniverPresetSheetsCoreEnUS from '@univerjs/preset-sheets-core/locales/en-US'
import '@univerjs/preset-sheets-core/lib/index.css'
import { Download, FileSpreadsheet, Loader2, Radio, Save } from 'lucide-react'
import Papa from 'papaparse'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { KanriYjsProvider } from '@/features/collab/yjsProvider'

interface LegacySheetTab {
  id: string
  name: string
  rows: string[][]
}

interface LegacySheetWorkbook {
  format: 'kanri.sheet.v1'
  sheets: LegacySheetTab[]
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

function parseToUniverWorkbook(rawText: string, fallbackName: string): Partial<IWorkbookData> {
  const trimmed = rawText.trim()
  if (!trimmed) return defaultUniverWorkbook(fallbackName)
  try {
    const parsed = JSON.parse(trimmed) as Record<string, unknown>
    if (parsed && typeof parsed === 'object' && parsed.format === 'kanri.univer.v1' && parsed.workbook) {
      return parsed.workbook as Partial<IWorkbookData>
    }
    // Migrate legacy kanri.sheet.v1 2D string grids into full Univer workbook snapshot.
    if (parsed && parsed.format === 'kanri.sheet.v1' && Array.isArray(parsed.sheets)) {
      const legacy = parsed as unknown as LegacySheetWorkbook
      const sheetOrder: string[] = []
      const sheets: Record<string, Record<string, unknown>> = {}
      legacy.sheets.forEach((tab, idx) => {
        const sid = tab.id || `sheet-${idx + 1}`
        sheetOrder.push(sid)
        const cellData: Record<number, Record<number, { v?: string | number; f?: string }>> = {}
        ;(tab.rows ?? []).forEach((row, rIdx) => {
          const rowMap: Record<number, { v?: string | number; f?: string }> = {}
          row.forEach((val, cIdx) => {
            if (!val) return
            if (val.startsWith('=')) {
              rowMap[cIdx] = { f: val }
            } else {
              const num = Number(val)
              rowMap[cIdx] = Number.isFinite(num) && val.trim() !== '' ? { v: num } : { v: val }
            }
          })
          if (Object.keys(rowMap).length > 0) cellData[rIdx] = rowMap
        })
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
  } catch {
    // fallback below
  }
  return defaultUniverWorkbook(fallbackName)
}

interface OnlineSpreadsheetViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
  onNodeUpdated?: (node: SpaceNode) => void
}

export function OnlineSpreadsheetView({
  space,
  node,
  breadcrumbs,
  onNodeUpdated,
}: OnlineSpreadsheetViewProps) {
  const { t } = useTranslation('kanri')
  const canEdit = hasCapability(node.effectiveCapabilities, 'edit')
  const canDownload = hasCapability(node.effectiveCapabilities, 'download')
  const collabEnabled = useSiteConfigStore((s) => s.config.features.collabEnabled)
  const profile = useSessionStore((s) => s.profile)

  const mountRef = useRef<HTMLDivElement | null>(null)
  const univerApiRef = useRef<ReturnType<typeof createUniver>['univerAPI'] | null>(null)
  const collabRef = useRef<KanriYjsProvider | null>(null)
  const applyingRemoteRef = useRef(false)

  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [versionNo, setVersionNo] = useState(node.currentVersionNo)
  const [collabConnected, setCollabConnected] = useState(false)

  useEffect(() => {
    let cancelled = false
    let disposeUniver: (() => void) | null = null
    let activeProvider: KanriYjsProvider | null = null

    async function boot() {
      setLoading(true)
      let initialSnapshot: Partial<IWorkbookData> = defaultUniverWorkbook(node.name)
      try {
        const res = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId)
        if (cancelled) return
        setVersionNo(res.versionNo)
        initialSnapshot = parseToUniverWorkbook(res.content ?? '', node.name)
      } catch (err) {
        if (!cancelled) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      }
      if (cancelled || !mountRef.current) return

      const { univer, univerAPI } = createUniver({
        locale: LocaleType.EN_US,
        locales: {
          [LocaleType.EN_US]: mergeLocales(UniverPresetSheetsCoreEnUS),
        },
        presets: [
          UniverSheetsCorePreset({
            container: mountRef.current,
          }),
        ],
      })
      univerApiRef.current = univerAPI
      univerAPI.createWorkbook(initialSnapshot)
      disposeUniver = () => {
        univerApiRef.current = null
        univer.dispose()
      }
      setLoading(false)

      // Bridge live changes to Kanri's authoritative Y.Doc ("sheets" map) when collab is enabled.
      if (collabEnabled && canEdit) {
        const { KanriYjsProvider: ProviderCtor } = await import('@/features/collab/yjsProvider')
        if (cancelled) return
        const provider = new ProviderCtor({
          spaceId: space.spaceId,
          nodeId: node.nodeId,
          mode: 'sheet',
          allowOfflineCache: canDownload,
          user: {
            accountId: profile?.accountId,
            name: profile?.nickname?.trim() || profile?.username || 'Editor',
            avatar: profile?.avatar,
          },
        })
        activeProvider = provider
        collabRef.current = provider

        provider.subscribeStatus((snap) => {
          if (!cancelled) setCollabConnected(snap.status === 'connected' && snap.synced)
        })

        provider.sheets.observe((_ev, tr) => {
          if (tr.origin === 'local-univer' || cancelled) return
          const remoteJson = provider.sheets.get('workbookJson')
          if (typeof remoteJson === 'string' && univerApiRef.current) {
            try {
              const parsed = JSON.parse(remoteJson) as Partial<IWorkbookData>
              applyingRemoteRef.current = true
              univerApiRef.current.createWorkbook(parsed)
            } catch {
              // ignore malformed remote snapshot
            } finally {
              applyingRemoteRef.current = false
            }
          }
        })

        const evtApi = univerAPI as unknown as {
          addEvent?: (
            event: unknown,
            cb: (params: { id?: string }) => void,
          ) => { dispose?: () => void }
          Event?: { CommandExecuted?: unknown }
        }
        if (evtApi.addEvent && evtApi.Event?.CommandExecuted) {
          evtApi.addEvent(evtApi.Event.CommandExecuted, (cmd) => {
            if (applyingRemoteRef.current || !String(cmd?.id ?? '').includes('mutation')) return
            const wb = univerApiRef.current?.getActiveWorkbook()
            if (!wb) return
            try {
              const snapJson = JSON.stringify(wb.save())
              provider.doc.transact(() => {
                provider.sheets.set('workbookJson', snapJson)
              }, 'local-univer')
            } catch {
              // ignore transient command snapshot error
            }
          })
        }
      }
    }

    void boot()
    return () => {
      cancelled = true
      activeProvider?.destroy()
      collabRef.current = null
      disposeUniver?.()
    }
  }, [space.spaceId, node.nodeId, node.name, collabEnabled, canEdit, canDownload, profile?.accountId, profile?.nickname, profile?.username, profile?.avatar, t])

  const handleSave = useCallback(async () => {
    const wb = univerApiRef.current?.getActiveWorkbook()
    if (!wb || saving) return
    setSaving(true)
    try {
      const payload = JSON.stringify({
        format: 'kanri.univer.v1',
        workbook: wb.save(),
      })
      const updated = await nodesAPI.updateFileContent(space.spaceId, node.nodeId, {
        content: payload,
        baseVersionNo: versionNo,
        changeNote: 'Updated spreadsheet workbook',
      })
      setVersionNo(updated.currentVersionNo)
      onNodeUpdated?.(updated)
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }, [space.spaceId, node.nodeId, versionNo, saving, onNodeUpdated, t])

  const handleExportCsv = useCallback(() => {
    const wb = univerApiRef.current?.getActiveWorkbook()
    if (!wb) return
    const snapshot = wb.save() as IWorkbookData
    const firstId = snapshot.sheetOrder?.[0]
    const sheet = firstId ? snapshot.sheets?.[firstId] : undefined
    const cellData = (sheet?.cellData ?? {}) as Record<string, Record<string, { v?: unknown }>>
    const maxRow = Math.max(0, ...Object.keys(cellData).map(Number))
    const rows: string[][] = []
    for (let r = 0; r <= maxRow; r += 1) {
      const rowObj = cellData[String(r)] ?? {}
      const maxCol = Math.max(0, ...Object.keys(rowObj).map(Number))
      const row: string[] = []
      for (let c = 0; c <= maxCol; c += 1) {
        const v = rowObj[String(c)]?.v
        row.push(v === undefined || v === null ? '' : String(v))
      }
      rows.push(row)
    }
    const csv = Papa.unparse(rows)
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${node.name.replace(/\.ksheet$/i, '')}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }, [node.name])

  return (
    <div className="flex h-[calc(100vh-3.5rem)] flex-col bg-background" data-testid="univer-spreadsheet-view">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <FileSpreadsheet className="size-4 shrink-0 text-emerald-600" />
          <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />
          {collabConnected && (
            <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
              <Radio className="size-3 animate-pulse" />
              Live Yjs
            </span>
          )}
        </div>
        <div className="flex items-center gap-1.5">
          {canDownload && (
            <Button type="button" size="sm" variant="outline" className="h-7 gap-1 text-xs" onClick={handleExportCsv}>
              <Download className="size-3.5" />
              CSV
            </Button>
          )}
          {canEdit && (
            <Button type="button" size="sm" className="h-7 gap-1 text-xs" disabled={saving} onClick={() => void handleSave()}>
              {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
              {t('common.save')}
            </Button>
          )}
        </div>
      </div>

      <div className="relative flex-1 overflow-hidden">
        {loading && (
          <div className="absolute inset-0 z-10 flex items-center justify-center bg-background/80">
            <Loader2 className="size-6 animate-spin text-muted-foreground" />
          </div>
        )}
        <div ref={mountRef} className="h-full w-full" />
      </div>
    </div>
  )
}
