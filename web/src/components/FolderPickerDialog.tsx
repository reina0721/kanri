import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { listTree } from '@/lib/api/nodes'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { cn } from '@/lib/utils'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { ChevronDown, ChevronRight, Folder, FolderRoot, Loader2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

const ROOT_KEY = '__root__'

interface FolderPickerDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  spaceName?: string
  title: string
  description?: string
  confirmLabel: string
  excludeNodeId?: string
  excludeNodeIds?: string[]
  initialTargetParentId?: string
  showNameInput?: boolean
  initialName?: string
  nameLabel?: string
  onConfirm: (targetParentId: string, name?: string) => Promise<void> | void
}

export function FolderPickerDialog({
  open,
  onOpenChange,
  spaceId,
  spaceName,
  title,
  description,
  confirmLabel,
  excludeNodeId,
  excludeNodeIds,
  initialTargetParentId = '',
  showNameInput = false,
  initialName = '',
  nameLabel,
  onConfirm,
}: FolderPickerDialogProps) {
  const { t } = useTranslation('kanri')

  const [selectedId, setSelectedId] = useState<string>(initialTargetParentId)
  const [name, setName] = useState(initialName)
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})
  const [childrenMap, setChildrenMap] = useState<Record<string, SpaceNode[]>>({})
  const [loadingMap, setLoadingMap] = useState<Record<string, boolean>>({})
  const [submitting, setSubmitting] = useState(false)

  const loadFolderChildren = useCallback(
    async (parentId?: string) => {
      const key = parentId || ROOT_KEY
      setLoadingMap((m) => ({ ...m, [key]: true }))
      try {
        const { items } = await listTree(spaceId, {
          parentId: parentId || undefined,
          page: 1,
          pageSize: 100,
        })
        const folders = items.filter((it) => it.kind === 'folder')
        setChildrenMap((m) => ({ ...m, [key]: folders }))
      } catch {
        setChildrenMap((m) => ({ ...m, [key]: [] }))
      } finally {
        setLoadingMap((m) => ({ ...m, [key]: false }))
      }
    },
    [spaceId],
  )

  useEffect(() => {
    if (!open || !spaceId) return
    setSelectedId(initialTargetParentId)
    setName(initialName)
    setExpanded({})
    setChildrenMap({})
    void loadFolderChildren(undefined)
  }, [open, spaceId, initialTargetParentId, initialName, loadFolderChildren])

  const handleToggle = (folderId: string) => {
    const willOpen = !expanded[folderId]
    setExpanded((e) => ({ ...e, [folderId]: willOpen }))
    if (willOpen && !childrenMap[folderId]) {
      void loadFolderChildren(folderId)
    }
  }

  const nameErr = showNameInput ? validateWindowsFilename(name) : null

  const handleSubmit = async () => {
    if (showNameInput && nameErr) return
    setSubmitting(true)
    try {
      await onConfirm(selectedId, showNameInput ? name.trim() : undefined)
      onOpenChange(false)
    } finally {
      setSubmitting(false)
    }
  }

  const renderBranch = (parentKey: string, depth: number) => {
    const folders = childrenMap[parentKey] ?? []
    if (loadingMap[parentKey] && folders.length === 0) {
      return (
        <div
          className="flex items-center gap-1.5 py-1.5 text-xs text-muted-foreground"
          style={{ paddingLeft: `${depth * 16 + 24}px` }}
        >
          <Loader2 className="size-3 animate-spin" />
          {t('common.loading')}
        </div>
      )
    }
    const excludedSet = new Set<string>(excludeNodeIds ?? [])
    if (excludeNodeId) excludedSet.add(excludeNodeId)

    return folders.map((folder) => {
      const isExcluded =
        excludedSet.size > 0 &&
        (excludedSet.has(folder.nodeId) ||
          (folder.ancestorIds ?? []).some((id) => excludedSet.has(id)))
      const isSelectable =
        !isExcluded &&
        !folder.traverseOnly &&
        (hasCapability(folder.effectiveCapabilities, 'create') ||
          hasCapability(folder.effectiveCapabilities, 'rename_move') ||
          hasCapability(folder.effectiveCapabilities, 'history_restore'))
      const isSelected = selectedId === folder.nodeId
      const isOpen = Boolean(expanded[folder.nodeId])
      return (
        <div key={folder.nodeId}>
          <div
            className={cn(
              'flex items-center gap-1 rounded-md px-2 py-1.5 text-sm transition-colors',
              isSelected
                ? 'bg-primary/10 text-primary font-medium'
                : isSelectable
                  ? 'hover:bg-accent/60 cursor-pointer'
                  : 'opacity-55',
            )}
            style={{ paddingLeft: `${depth * 16 + 8}px` }}
          >
            <button
              type="button"
              className="p-0.5 rounded hover:bg-accent"
              onClick={() => handleToggle(folder.nodeId)}
              aria-label={folder.name}
            >
              {isOpen ? (
                <ChevronDown className="size-3.5 text-muted-foreground" />
              ) : (
                <ChevronRight className="size-3.5 text-muted-foreground" />
              )}
            </button>
            <button
              type="button"
              disabled={!isSelectable}
              onClick={() => isSelectable && setSelectedId(folder.nodeId)}
              className="flex items-center gap-1.5 flex-1 min-w-0 text-left disabled:cursor-not-allowed"
            >
              <Folder className="size-4 shrink-0 text-amber-500" />
              <span className="truncate">{folder.name}</span>
              {folder.traverseOnly && (
                <span className="text-[10px] text-muted-foreground shrink-0">
                  ({t('tree.traverseOnlyBadge')})
                </span>
              )}
            </button>
          </div>
          {isOpen && renderBranch(folder.nodeId, depth + 1)}
        </div>
      )
    })
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>

        <div className="space-y-3">
          {showNameInput && (
            <div className="space-y-1">
              <Label>{nameLabel || t('folder.nameCol')}</Label>
              <Input
                value={name}
                onChange={(e) => setName(e.target.value)}
                autoFocus
              />
              {name.length > 0 && nameErr && (
                <p className="text-xs text-destructive">
                  {t(`tree.filenameError.${nameErr}`)}
                </p>
              )}
            </div>
          )}

          <div className="rounded-lg border border-border/70 max-h-64 overflow-y-auto p-1.5 space-y-0.5">
            <button
              type="button"
              onClick={() => setSelectedId('')}
              className={cn(
                'w-full flex items-center gap-2 rounded-md px-2 py-1.5 text-sm text-left transition-colors',
                selectedId === ''
                  ? 'bg-primary/10 text-primary font-medium'
                  : 'hover:bg-accent/60',
              )}
            >
              <FolderRoot className="size-4 text-primary shrink-0" />
              <span className="truncate">
                {spaceName ? `${spaceName} (${t('tree.moveToRoot')})` : t('tree.moveToRoot')}
              </span>
            </button>
            {renderBranch(ROOT_KEY, 1)}
          </div>
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button
            type="button"
            disabled={submitting || (showNameInput && Boolean(nameErr))}
            onClick={handleSubmit}
          >
            {submitting && <Loader2 className="size-3.5 animate-spin mr-1" />}
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
