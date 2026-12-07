import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Progress } from '@/components/ui/progress'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { isConflictError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import { uploadBlobWithDedup } from '@/lib/api/storage'
import type { BreadcrumbItem, Space, SpaceNode } from '@/lib/api/types'
import { hasCapability, isMarkdownFile } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { useDrawersStore } from '@/stores/drawers'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserSettingsStore } from '@/stores/userSettings'
import { formatDistanceToNow } from 'date-fns'
import {
  BookOpen,
  File,
  FilePlus2,
  FileText,
  Folder,
  FolderPlus,
  LayoutGrid,
  List,
  Lock,
  Shield,
  Upload,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'

const EMPTY_NODES: SpaceNode[] = []

interface FolderViewProps {
  space: Space
  folder: SpaceNode | null // null => space root
  breadcrumbs: BreadcrumbItem[]
}

export function FolderView({ space, folder, breadcrumbs }: FolderViewProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  const defaultViewMode = useUserSettingsStore((s) => s.defaultViewMode)
  const setDefaultViewMode = useUserSettingsStore((s) => s.setDefaultViewMode)

  const parentKey = folder?.nodeId || ROOT_KEY
  const children = useTreeStore((s) => s.childrenByParent[parentKey] ?? EMPTY_NODES)
  const loading = useTreeStore((s) => Boolean(s.loadingParents[parentKey]))
  const loadChildren = useTreeStore((s) => s.loadChildren)
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const openAcl = useDrawersStore((s) => s.openAcl)

  const [readmeContent, setReadmeContent] = useState<string | null>(null)
  const [dragActive, setDragActive] = useState(false)
  const [uploadState, setUploadState] = useState<{
    filename: string
    percent: number
  } | null>(null)
  const [createKind, setCreateKind] = useState<'folder' | 'doc' | null>(null)
  const [createName, setCreateName] = useState('')
  const [creating, setCreating] = useState(false)

  const caps = folder ? folder.effectiveCapabilities : space.effectiveCapabilities
  const canCreateFolder = hasCapability(caps, 'create')
  const canUpload = hasCapability(caps, 'create')
  const canManageAcl = hasCapability(caps, 'manage_acl')

  useEffect(() => {
    void loadChildren(space.spaceId, folder?.nodeId)
  }, [space.spaceId, folder?.nodeId, loadChildren])

  const readmeNode = useMemo(
    () =>
      children.find(
        (c) => c.kind === 'file' && !c.traverseOnly && c.name.toLowerCase() === 'readme.md',
      ) ?? null,
    [children],
  )

  useEffect(() => {
    if (!readmeNode) {
      setReadmeContent(null)
      return
    }
    const ctrl = new AbortController()
    nodesAPI
      .readNodeTextContent(space.spaceId, readmeNode.nodeId, ctrl.signal)
      .then((res) => setReadmeContent(res.content))
      .catch(() => setReadmeContent(null))
    return () => ctrl.abort()
  }, [space.spaceId, readmeNode])

  const handleUploadFiles = useCallback(
    async (files: FileList | File[]) => {
      const list = Array.from(files)
      if (list.length === 0) return

      for (const file of list) {
        const errCode = validateWindowsFilename(file.name)
        if (errCode) {
          toast.error(`${file.name}: ${t(`tree.filenameError.${errCode}`)}`)
          continue
        }
        try {
          setUploadState({ filename: file.name, percent: 5 })
          const blob = await uploadBlobWithDedup(file, (percent) => {
            setUploadState({ filename: file.name, percent })
          })
          const created = await nodesAPI.createFile(space.spaceId, {
            parentId: folder?.nodeId,
            name: file.name,
            blobHash: blob.sha256,
            mimeType: blob.mimeType,
            changeNote: `Uploaded ${file.name}`,
          })
          upsertNode(created)
          if (blob.deduplicated) {
            toast.success(t('folder.dedupSuccess', { name: file.name }))
          } else {
            toast.success(t('folder.uploadSuccess', { name: file.name }))
          }
        } catch (err) {
          if (isConflictError(err)) {
            toast.error(t('folder.uploadConflictAppendOnly', { name: file.name }))
          } else {
            toast.error(mapApiError(err, t('common.unknownError')).message)
          }
        }
      }
      setUploadState(null)
    },
    [folder?.nodeId, space.spaceId, t, upsertNode],
  )

  const handleCreateSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!createKind) return
    const candidate =
      createKind === 'doc' && !createName.trim().includes('.')
        ? `${createName.trim()}.md`
        : createName.trim()
    const errCode = validateWindowsFilename(candidate)
    if (errCode) {
      toast.error(t(`tree.filenameError.${errCode}`))
      return
    }
    setCreating(true)
    try {
      if (createKind === 'folder') {
        const created = await nodesAPI.createFolder(space.spaceId, {
          parentId: folder?.nodeId,
          name: candidate,
        })
        upsertNode(created)
        setCreateKind(null)
        setCreateName('')
        navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
      } else {
        const heading = candidate.replace(/\.(md|markdown|txt)$/i, '')
        const created = await nodesAPI.createFile(space.spaceId, {
          parentId: folder?.nodeId,
          name: candidate,
          content: `# ${heading}\n\n`,
          mimeType: candidate.toLowerCase().endsWith('.md') ? 'text/markdown' : 'text/plain',
          changeNote: 'Created document',
        })
        upsertNode(created)
        setCreateKind(null)
        setCreateName('')
        navigate(`/s/${space.spaceId}/node/${created.nodeId}?mode=edit`)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  return (
    <div
      className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8"
      onDragOver={(e) => {
        if (!canUpload) return
        if (e.dataTransfer.types.includes('Files')) {
          e.preventDefault()
          setDragActive(true)
        }
      }}
      onDragLeave={() => setDragActive(false)}
      onDrop={(e) => {
        setDragActive(false)
        if (!canUpload) return
        if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
          e.preventDefault()
          void handleUploadFiles(e.dataTransfer.files)
        }
      }}
    >
      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      <div className="flex flex-wrap items-start justify-between gap-4 border-b pb-4">
        <div className="space-y-1">
          <h1 className="text-2xl font-semibold tracking-tight">
            {folder ? folder.name : space.name}
          </h1>
          {!folder && space.description && (
            <p className="text-sm text-muted-foreground">{space.description}</p>
          )}
          <p className="text-xs text-muted-foreground">
            {t('folder.itemsCount', { count: children.length })}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {canUpload && (
            <>
              <Button
                size="sm"
                onClick={() => {
                  setCreateName('')
                  setCreateKind('doc')
                }}
                className="gap-1.5"
                data-testid="folder-new-doc-btn"
              >
                <FilePlus2 className="size-4" />
                <span>{t('tree.newDoc')}</span>
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => fileInputRef.current?.click()}
                className="gap-1.5"
                data-testid="folder-upload-btn"
              >
                <Upload className="size-4" />
                <span>{t('tree.uploadFiles')}</span>
              </Button>
              <input
                ref={fileInputRef}
                type="file"
                multiple
                className="hidden"
                onChange={(e) => {
                  if (e.target.files) {
                    void handleUploadFiles(e.target.files)
                    e.target.value = ''
                  }
                }}
              />
            </>
          )}
          {canCreateFolder && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setCreateName('')
                setCreateKind('folder')
              }}
              className="gap-1.5"
              data-testid="folder-new-folder-btn"
            >
              <FolderPlus className="size-4" />
              <span>{t('tree.newFolder')}</span>
            </Button>
          )}
          {canManageAcl && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openAcl(space.spaceId, folder)}
              className="gap-1.5"
              data-testid="folder-acl-btn"
            >
              <Shield className="size-4" />
              <span>{t('tree.permissions')}</span>
            </Button>
          )}
          <div className="flex items-center rounded-md border bg-muted-surface/40 p-0.5">
            <Button
              type="button"
              variant={defaultViewMode === 'list' ? 'secondary' : 'ghost'}
              size="icon"
              className="h-7 w-7"
              title={t('folder.listView')}
              onClick={() => setDefaultViewMode('list')}
            >
              <List className="size-3.5" />
            </Button>
            <Button
              type="button"
              variant={defaultViewMode === 'grid' ? 'secondary' : 'ghost'}
              size="icon"
              className="h-7 w-7"
              title={t('folder.gridView')}
              onClick={() => setDefaultViewMode('grid')}
            >
              <LayoutGrid className="size-3.5" />
            </Button>
          </div>
        </div>
      </div>

      {uploadState && (
        <div className="space-y-2 rounded-xl border bg-card p-4">
          <div className="flex items-center justify-between text-xs font-medium">
            <span>
              {t('folder.uploading', {
                name: uploadState.filename,
                percent: uploadState.percent,
              })}
            </span>
          </div>
          <Progress value={uploadState.percent} className="h-2" />
        </div>
      )}

      {dragActive && canUpload && (
        <div className="flex flex-col items-center justify-center rounded-xl border-2 border-dashed border-primary bg-primary/5 p-8 text-center">
          <Upload className="mb-2 size-7 text-primary" />
          <p className="text-sm font-medium">{t('folder.dropZoneTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('folder.dropZoneHint')}</p>
        </div>
      )}

      {readmeContent !== null && (
        <section className="page-viewer__content rounded-xl border bg-card/60 p-6">
          <div className="mb-3 flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-muted-foreground">
            <BookOpen className="size-3.5 text-primary" />
            <span>{t('folder.readmeTitle')}</span>
          </div>
          <MarkdownPreview content={readmeContent} enableHeadlineLinks={false} />
        </section>
      )}

      {loading && children.length === 0 ? (
        <div className="py-12 text-center text-sm text-muted-foreground">
          {t('common.loading')}
        </div>
      ) : children.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed py-14 text-center">
          <Folder className="size-9 text-muted-foreground/40" />
          <p className="text-sm font-medium text-muted-foreground">{t('tree.emptyFolder')}</p>
          {canUpload && (
            <p className="max-w-md text-xs text-muted-foreground">{t('folder.dropZoneHint')}</p>
          )}
        </div>
      ) : defaultViewMode === 'grid' ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {children.map((item) => (
            <button
              key={item.nodeId}
              type="button"
              onClick={() => navigate(`/s/${space.spaceId}/node/${item.nodeId}`)}
              className="flex flex-col gap-2 rounded-xl border bg-card p-4 text-left transition-all hover:border-primary/40 hover:shadow-xs"
              data-testid={`folder-card-${item.name}`}
            >
              <div className="flex items-center gap-2.5">
                {item.kind === 'folder' ? (
                  <Folder className="size-5 shrink-0 text-amber-500" />
                ) : isMarkdownFile(item.name, item.mimeType) ? (
                  <FileText className="size-5 shrink-0 text-primary" />
                ) : (
                  <File className="size-5 shrink-0 text-muted-foreground" />
                )}
                <span className="truncate font-medium">{item.name}</span>
                {item.traverseOnly && (
                  <Lock className="ml-auto size-3.5 shrink-0 text-muted-foreground" />
                )}
              </div>
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>
                  {item.kind === 'file' && item.sizeBytes !== undefined
                    ? formatBytes(item.sizeBytes)
                    : item.kind === 'folder'
                      ? 'Folder'
                      : ''}
                </span>
                <span>
                  {item.updatedAt
                    ? formatDistanceToNow(new Date(item.updatedAt), { addSuffix: true })
                    : ''}
                </span>
              </div>
            </button>
          ))}
        </div>
      ) : (
        <div className="overflow-hidden rounded-xl border bg-card">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b bg-muted-surface/40 text-left text-xs text-muted-foreground">
                <th className="px-4 py-2.5 font-medium">{t('folder.nameCol')}</th>
                <th className="hidden px-4 py-2.5 font-medium sm:table-cell">
                  {t('folder.sizeCol')}
                </th>
                <th className="hidden px-4 py-2.5 font-medium md:table-cell">
                  {t('folder.versionCol')}
                </th>
                <th className="px-4 py-2.5 text-right font-medium">{t('folder.updatedCol')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {children.map((item) => (
                <tr
                  key={item.nodeId}
                  onClick={() => navigate(`/s/${space.spaceId}/node/${item.nodeId}`)}
                  className="cursor-pointer transition-colors hover:bg-muted-surface/50"
                  data-testid={`folder-row-${item.name}`}
                >
                  <td className="px-4 py-2.5">
                    <div className="flex items-center gap-2.5">
                      {item.kind === 'folder' ? (
                        <Folder className="size-4 shrink-0 text-amber-500" />
                      ) : isMarkdownFile(item.name, item.mimeType) ? (
                        <FileText className="size-4 shrink-0 text-primary" />
                      ) : (
                        <File className="size-4 shrink-0 text-muted-foreground" />
                      )}
                      <span className="font-medium">{item.name}</span>
                      {item.traverseOnly && (
                        <span className="inline-flex items-center gap-0.5 rounded bg-muted-surface px-1.5 py-0.5 text-[10px] text-muted-foreground">
                          <Lock className="size-2.5" />
                          {t('tree.traverseOnlyBadge')}
                        </span>
                      )}
                    </div>
                  </td>
                  <td className="hidden px-4 py-2.5 text-xs text-muted-foreground sm:table-cell">
                    {item.kind === 'file' && item.sizeBytes !== undefined
                      ? formatBytes(item.sizeBytes)
                      : '—'}
                  </td>
                  <td className="hidden px-4 py-2.5 text-xs text-muted-foreground md:table-cell">
                    {item.kind === 'file' && item.currentVersionNo
                      ? t('viewer.versionTag', { version: item.currentVersionNo })
                      : '—'}
                  </td>
                  <td className="px-4 py-2.5 text-right text-xs text-muted-foreground">
                    {item.updatedAt
                      ? formatDistanceToNow(new Date(item.updatedAt), { addSuffix: true })
                      : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <Dialog open={createKind !== null} onOpenChange={(o) => !o && setCreateKind(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>
              {createKind === 'folder' ? t('tree.newFolder') : t('tree.newDoc')}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreateSubmit(e)} className="space-y-4">
            <Input
              value={createName}
              onChange={(e) => setCreateName(e.target.value)}
              placeholder={
                createKind === 'doc'
                  ? t('tree.docNamePlaceholder')
                  : t('tree.folderNamePlaceholder')
              }
              autoFocus
              required
              data-testid="folder-create-input"
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateKind(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating} data-testid="folder-create-submit">
                {creating ? t('common.saving') : t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
