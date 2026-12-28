'use client'

import './i18n'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown, ChevronRight, Folder, FolderRoot, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { nodesAPI } from '@/lib/api'
import { cn, validateWindowsFilename } from '@/lib/utils'
import { hasCapability, type ExtendedSpaceNode } from './types'

const ROOT_KEY = '__root__'

export interface FolderPickerDialogProps {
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
  const [name, setName] = useState<string>(initialName)
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})
  const [foldersByParent, setFoldersByParent] = useState<Record<string, ExtendedSpaceNode[]>>({})
  const [loadingMap, setLoadingMap] = useState<Record<string, boolean>>({})
  const [submitting, setSubmitting] = useState(false)

  const loadChildren = useCallback(
    async (parentId: string) => {
      const key = parentId || ROOT_KEY
      setLoadingMap((prev) => ({ ...prev, [key]: true }))
      try {
        const res = await nodesAPI.listTree(spaceId, {
          parentId: parentId || undefined,
          page: 1,
          pageSize: 200,
        })
        const onlyFolders = res.items.filter(
          (item) => item.kind === 'folder',
        ) as ExtendedSpaceNode[]
        setFoldersByParent((prev) => ({ ...prev, [key]: onlyFolders }))
      } catch {
        setFoldersByParent((prev) => ({ ...prev, [key]: [] }))
      } finally {
        setLoadingMap((prev) => ({ ...prev, [key]: false }))
      }
    },
    [spaceId],
  )

  useEffect(() => {
    if (!open || !spaceId) return
    setSelectedId(initialTargetParentId)
    setName(initialName)
    setExpanded({})
    setFoldersByParent({})
    void loadChildren('')
  }, [open, spaceId, initialTargetParentId, initialName, loadChildren])

  const handleToggle = (folderId: string) => {
    const willOpen = !expanded[folderId]
    setExpanded((prev) => ({ ...prev, [folderId]: willOpen }))
    if (willOpen && !foldersByParent[folderId]) {
      void loadChildren(folderId)
    }
  }

  const nameErr = showNameInput ? validateWindowsFilename(name) : null

  const handleSubmit = async () => {
    if (submitting || (showNameInput && nameErr)) return
    setSubmitting(true)
    try {
      await onConfirm(selectedId, showNameInput ? name.trim() : undefined)
      onOpenChange(false)
    } finally {
      setSubmitting(false)
    }
  }

  const renderBranch = (parentKey: string, depth: number) => {
    const folders = foldersByParent[parentKey] ?? []
    if (loadingMap[parentKey] && folders.length === 0) {
      return (
        <div
          className="flex items-center gap-1.5 py-1.5 text-xs text-muted-foreground"
          style={{ paddingLeft: `${depth * 16 + 24}px` }}
        >
          <Loader2 className="size-3 animate-spin" />
          <span>{t('common.loading')}</span>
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
        (!folder.effectiveCapabilities ||
          folder.effectiveCapabilities.length === 0 ||
          hasCapability(folder.effectiveCapabilities, 'create') ||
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
                ? 'bg-primary/10 font-medium text-primary'
                : isSelectable
                  ? 'cursor-pointer hover:bg-accent/60'
                  : 'opacity-50',
            )}
            style={{ paddingLeft: `${depth * 16 + 8}px` }}
          >
            <button
              type="button"
              className="rounded p-0.5 hover:bg-accent"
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
              className="flex min-w-0 flex-1 items-center gap-1.5 text-left disabled:cursor-not-allowed"
            >
              <Folder className="size-4 shrink-0 text-amber-500" />
              <span className="truncate">{folder.name}</span>
              {folder.traverseOnly && (
                <span className="shrink-0 text-[10px] text-muted-foreground">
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
      <DialogContent className="sm:max-w-md" data-testid="folder-picker-dialog">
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
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    void handleSubmit()
                  }
                }}
                autoFocus
              />
              {name.length > 0 && nameErr && (
                <p className="text-xs text-destructive">
                  {t(`tree.filenameError.${nameErr}`)}
                </p>
              )}
            </div>
          )}

          <div className="max-h-64 space-y-0.5 overflow-y-auto rounded-lg border border-border/70 p-1.5">
            <button
              type="button"
              onClick={() => setSelectedId('')}
              className={cn(
                'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm transition-colors',
                selectedId === ''
                  ? 'bg-primary/10 font-medium text-primary'
                  : 'hover:bg-accent/60',
              )}
            >
              <FolderRoot className="size-4 shrink-0 text-primary" />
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
            onClick={() => void handleSubmit()}
            data-testid="folder-picker-confirm"
          >
            {submitting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
