'use client'

import { useRef, useState, type FormEvent } from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  FileSpreadsheet,
  FileText,
  FolderPlus,
  FolderUp,
  GitFork,
  Import,
  LayoutTemplate,
  ListChecks,
  Loader2,
  PenTool,
  Plus,
  Table2,
  Upload,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, spacesAPI } from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { validateWindowsFilename } from '@/lib/utils'
import {
  UploadPreflightDialog,
  buildUploadIgnoreMatcher,
  detectSecretRisk,
  extractInputEntries,
  extractLocalIgnoreFiles,
  hasCapability,
  normalizeUploadIgnoreConfig,
  useUploadQueueStore,
  type DroppedFileEntry,
  type UploadPreflightPayload,
} from '@/features/spaces-drive'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

type SuiteTemplateKey = 'doc' | 'form' | 'bitable' | 'sheet' | 'whiteboard' | 'mindnote' | 'folder'

const CREATE_SUITE_ITEMS: ReadonlyArray<{
  key: Exclude<SuiteTemplateKey, 'folder'>
  icon: typeof FileText
  iconClassName: string
  labelKey: string
  descKey: string
}> = [
  {
    key: 'doc',
    icon: FileText,
    iconClassName: 'text-blue-500',
    labelKey: 'shell.createMenu.cloudDoc',
    descKey: 'shell.createMenu.cloudDocDesc',
  },
  {
    key: 'form',
    icon: ListChecks,
    iconClassName: 'text-violet-500',
    labelKey: 'shell.createMenu.form',
    descKey: 'shell.createMenu.formDesc',
  },
  {
    key: 'bitable',
    icon: Table2,
    iconClassName: 'text-indigo-500',
    labelKey: 'shell.createMenu.bitable',
    descKey: 'shell.createMenu.bitableDesc',
  },
  {
    key: 'sheet',
    icon: FileSpreadsheet,
    iconClassName: 'text-emerald-600',
    labelKey: 'shell.createMenu.sheet',
    descKey: 'shell.createMenu.sheetDesc',
  },
  {
    key: 'whiteboard',
    icon: PenTool,
    iconClassName: 'text-pink-500',
    labelKey: 'shell.createMenu.whiteboard',
    descKey: 'shell.createMenu.whiteboardDesc',
  },
  {
    key: 'mindnote',
    icon: GitFork,
    iconClassName: 'text-cyan-600',
    labelKey: 'shell.createMenu.mindnote',
    descKey: 'shell.createMenu.mindnoteDesc',
  },
]

const SUITE_DEFAULTS: Record<
  Exclude<SuiteTemplateKey, 'folder'>,
  { ext: string; mimeType: string; content: string }
> = {
  doc: {
    ext: '.md',
    mimeType: 'text/markdown',
    content: '# Untitled\n\n',
  },
  form: {
    ext: '.kform',
    mimeType: 'application/vnd.kanri.form+json',
    content: JSON.stringify({ version: 1, title: 'Untitled Form', fields: [] }, null, 2),
  },
  bitable: {
    ext: '.kbase',
    mimeType: 'application/vnd.kanri.bitable+json',
    content: JSON.stringify({ version: 1, tables: [] }, null, 2),
  },
  sheet: {
    ext: '.ksheet',
    mimeType: 'application/vnd.kanri.sheet+json',
    content: JSON.stringify({ version: 1, sheets: [{ id: 'sheet-1', name: 'Sheet 1', cellData: {} }] }, null, 2),
  },
  whiteboard: {
    ext: '.kboard',
    mimeType: 'application/vnd.kanri.whiteboard+json',
    content: JSON.stringify({ type: 'excalidraw', version: 2, elements: [], appState: {} }, null, 2),
  },
  mindnote: {
    ext: '.kmind',
    mimeType: 'application/vnd.kanri.mindnote+json',
    content: JSON.stringify({ version: 1, root: { id: 'root', text: 'Central Topic', children: [] } }, null, 2),
  },
}

export function UnifiedCreateMenu({ onCreated }: { onCreated?: () => void }) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { settings, siteConfig } = useBootstrap()
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const spacesCache = useWorkspaceUiStore((s) => s.spacesCache)
  const enqueueFiles = useUploadQueueStore((s) => s.enqueueFiles)

  const targetSpaceId = activeSpaceId || spacesCache[0]?.spaceId || null

  const spaceQuery = useQuery({
    queryKey: ['space', targetSpaceId],
    queryFn: ({ signal }) => spacesAPI.getSpace(targetSpaceId!, signal),
    enabled: Boolean(targetSpaceId),
    staleTime: 30_000,
  })
  const activeSpace =
    spaceQuery.data ?? spacesCache.find((s) => s.spaceId === targetSpaceId) ?? null
  const canOverwrite = hasCapability(activeSpace?.effectiveCapabilities, 'edit')

  const [dialogKind, setDialogKind] = useState<SuiteTemplateKey | null>(null)
  const [itemName, setItemName] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [preflightOpen, setPreflightOpen] = useState(false)
  const [preflightPayload, setPreflightPayload] = useState<UploadPreflightPayload | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const folderInputRef = useRef<HTMLInputElement>(null)

  const openCreateDialog = (kind: SuiteTemplateKey) => {
    if (!targetSpaceId) {
      toast.error(t('shell.createMenu.selectSpaceFirst'))
      return
    }
    setItemName('')
    setDialogKind(kind)
  }

  const handleCreateSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!targetSpaceId || !dialogKind) return
    const raw = itemName.trim()
    const errKey = validateWindowsFilename(raw)
    if (errKey) {
      toast.error(t(`tree.filenameError.${errKey}`))
      return
    }

    setSubmitting(true)
    try {
      if (dialogKind === 'folder') {
        await nodesAPI.createFolder(targetSpaceId, { name: raw })
        await queryClient.invalidateQueries({ queryKey: ['tree', targetSpaceId] })
        toast.success(t('shell.createMenu.createSuccess', { name: raw }))
        setDialogKind(null)
        onCreated?.()
        return
      }

      const spec = SUITE_DEFAULTS[dialogKind]
      const finalName = raw.toLowerCase().endsWith(spec.ext) ? raw : `${raw}${spec.ext}`
      const created = await nodesAPI.createFile(targetSpaceId, {
        name: finalName,
        content: dialogKind === 'doc' ? `# ${raw.replace(/\.md$/i, '')}\n\n` : spec.content,
        mimeType: spec.mimeType,
      })
      await queryClient.invalidateQueries({ queryKey: ['tree', targetSpaceId] })
      toast.success(t('shell.createMenu.createSuccess', { name: created.name }))
      setDialogKind(null)
      router.push(`/s/${targetSpaceId}/${created.nodeId}`)
      onCreated?.()
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  const enqueueEntries = async (entries: DroppedFileEntry[]) => {
    if (!targetSpaceId || entries.length === 0) return
    await enqueueFiles({
      spaceId: targetSpaceId,
      entries,
      maxFileSizeBytes: activeSpace?.maxFileSizeBytes,
      canOverwrite,
      siteConfig,
    })
    onCreated?.()
  }

  const handleUploadFiles = async (files: FileList | null, fromDirectory = false) => {
    if (!files || files.length === 0) return
    if (!targetSpaceId) {
      toast.error(t('shell.createMenu.selectSpaceFirst'))
      return
    }
    const entries = extractInputEntries(files)
    if (entries.length === 0) return

    const userCfg = normalizeUploadIgnoreConfig(settings?.uploadIgnore)
    const hasDirectory = fromDirectory || entries.some((e) => Boolean(e.relativeDir))

    let spaceIgnoreFileText: string | undefined
    if (userCfg.respectSpaceIgnore) {
      try {
        const rootRes = await nodesAPI.listTree(targetSpaceId, { page: 1, pageSize: 100 })
        const ignoreNode = rootRes.items.find(
          (n) =>
            n.kind === 'file' &&
            !n.traverseOnly &&
            (n.name.toLowerCase() === '.kanriignore' || n.name.toLowerCase() === '.gitignore'),
        )
        if (ignoreNode) {
          const text = await nodesAPI.readNodeTextContent(targetSpaceId, ignoreNode.nodeId)
          spaceIgnoreFileText = text.content
        }
      } catch {
        // ignore space ignore read error
      }
    }

    const localIgnoreFiles = await extractLocalIgnoreFiles(entries)
    const matcher = buildUploadIgnoreMatcher({
      userConfig: userCfg,
      spaceId: targetSpaceId,
      spaceSharedPatterns: activeSpace?.uploadIgnorePatterns,
      spaceSharedPresets: activeSpace?.uploadIgnorePresets,
      spaceEnforced: Boolean(activeSpace?.uploadIgnoreEnforced),
      spaceIgnoreFileText,
      localIgnoreFiles,
      labels: {
        preset: (id) => t(`uploadRules.presets.${id}.title`),
        global: t('uploadRules.layerGlobal'),
        spaceShared: t('uploadRules.layerSpaceShared'),
        spacePersonal: t('uploadRules.layerSpacePersonal'),
        spaceFile: '.kanriignore',
        localFile: (p) => t('uploadRules.layerLocalFile', { path: p }),
      },
    })

    let anyIgnored = false
    let anySecret = false
    const allowedEntries: DroppedFileEntry[] = []
    for (const entry of entries) {
      const relPath = entry.relativeDir
        ? `${entry.relativeDir}/${entry.file.name}`
        : entry.file.name
      const res = matcher.evaluate(relPath, false)
      if (res.ignored) {
        anyIgnored = true
      } else {
        allowedEntries.push(entry)
        if (detectSecretRisk(relPath)) anySecret = true
      }
      if (res.riskLevel === 'secret' || detectSecretRisk(relPath)) {
        anySecret = true
      }
    }

    const shouldOpenPreflight =
      userCfg.preflightMode === 'always' ||
      (userCfg.preflightMode === 'silent' ? anySecret : hasDirectory || anyIgnored || anySecret)

    if (shouldOpenPreflight && activeSpace) {
      setPreflightPayload({
        entries,
        prunedDirs: [],
        localIgnoreFiles,
        spaceIgnoreFileText,
        hasDirectory,
      })
      setPreflightOpen(true)
      return
    }

    if (allowedEntries.length > 0) {
      await enqueueEntries(allowedEntries)
    }
  }

  const enabledSuites = siteConfig?.portal?.workspaceEnabledSuites
  const visibleSuiteItems =
    !enabledSuites || enabledSuites.length === 0
      ? CREATE_SUITE_ITEMS
      : CREATE_SUITE_ITEMS.filter((item) => enabledSuites.includes(item.key))

  return (
    <>
      <input
        ref={fileInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => {
          void handleUploadFiles(e.target.files, false)
          e.target.value = ''
        }}
      />
      <input
        ref={folderInputRef}
        type="file"
        multiple
        webkitdirectory=""
        className="hidden"
        onChange={(e) => {
          void handleUploadFiles(e.target.files, true)
          e.target.value = ''
        }}
      />

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="default"
            size="sm"
            className="w-full justify-center gap-1.5 shadow-xs"
            data-testid="unified-create-menu-btn"
          >
            <Plus className="size-4" />
            <span>{t('shell.createMenu.trigger')}</span>
          </Button>
        </DropdownMenuTrigger>

        <DropdownMenuContent align="start" className="w-64">
          {visibleSuiteItems.map((item) => {
            const Icon = item.icon
            return (
              <DropdownMenuItem key={item.key} onClick={() => openCreateDialog(item.key)}>
                <Icon className={`size-4 ${item.iconClassName}`} />
                <div className="min-w-0 flex-1">
                  <div className="font-medium">{t(item.labelKey)}</div>
                  <div className="truncate text-[11px] text-muted-foreground">
                    {t(item.descKey)}
                  </div>
                </div>
              </DropdownMenuItem>
            )
          })}

          {visibleSuiteItems.length > 0 && <DropdownMenuSeparator />}

          <DropdownMenuItem onClick={() => openCreateDialog('folder')}>
            <FolderPlus className="size-4 text-amber-500" />
            <span>{t('shell.createMenu.folder')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => fileInputRef.current?.click()}>
            <Upload className="size-4 text-muted-foreground" />
            <span>{t('shell.createMenu.uploadFiles')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => folderInputRef.current?.click()}>
            <FolderUp className="size-4 text-muted-foreground" />
            <span>{t('shell.createMenu.uploadFolder')}</span>
          </DropdownMenuItem>

          <DropdownMenuSeparator />

          <DropdownMenuItem
            onClick={() => {
              if (!targetSpaceId) return toast.error(t('shell.createMenu.selectSpaceFirst'))
              router.push(`/s/${targetSpaceId}/settings?tab=imports`)
              onCreated?.()
            }}
          >
            <Import className="size-4 text-muted-foreground" />
            <span>{t('shell.createMenu.importKb')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              router.push(targetSpaceId ? `/templates?spaceId=${targetSpaceId}` : '/templates')
              onCreated?.()
            }}
          >
            <LayoutTemplate className="size-4 text-muted-foreground" />
            <span>{t('shell.createMenu.fromTemplate')}</span>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Dialog open={dialogKind !== null} onOpenChange={(open) => !open && setDialogKind(null)}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>
              {dialogKind === 'folder'
                ? t('shell.createMenu.folder')
                : dialogKind === 'doc'
                  ? t('shell.createMenu.cloudDoc')
                  : dialogKind === 'form'
                    ? t('shell.createMenu.form')
                    : dialogKind === 'bitable'
                      ? t('shell.createMenu.bitable')
                      : dialogKind === 'sheet'
                        ? t('shell.createMenu.sheet')
                        : dialogKind === 'whiteboard'
                          ? t('shell.createMenu.whiteboard')
                          : t('shell.createMenu.mindnote')}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreateSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="create-item-name">
                {dialogKind === 'folder'
                  ? t('tree.folderNamePlaceholder')
                  : t('tree.docNamePlaceholder')}
              </Label>
              <Input
                id="create-item-name"
                value={itemName}
                onChange={(e) => setItemName(e.target.value)}
                autoFocus
                required
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDialogKind(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={submitting || !itemName.trim()}>
                {submitting && <Loader2 className="size-4 animate-spin" />}
                {t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {activeSpace && (
        <UploadPreflightDialog
          open={preflightOpen}
          onOpenChange={setPreflightOpen}
          space={activeSpace}
          payload={preflightPayload}
          onConfirmUpload={(selectedEntries) => void enqueueEntries(selectedEntries)}
        />
      )}
    </>
  )
}
