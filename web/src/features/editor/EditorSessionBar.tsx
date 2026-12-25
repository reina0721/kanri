import { FileTypeIcon } from '@/components/FileTypeIcon'
import { Button } from '@kanri/design-system/office'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import { WikiWidthToggle } from '@/features/workspace/WikiStageShell'
import type { ContentWidth } from '@/lib/contentWidth'
import { cn } from '@/lib/utils'
import type { AutoSaveStatus } from '@/stores/editor'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import type { EditorMode } from '@/stores/userSettings'
import { resolveVisualEditorFamily } from './editorCapabilities'
import {
  BookOpen,
  Check,
  ChevronDown,
  Columns2,
  FileCode2,
  GitPullRequestDraft,
  Loader2,
  MoreHorizontal,
  Radio,
  Save,
  Sparkles,
  Users,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

export interface EditorSessionBarProps {
  spaceId: string
  nodeId: string
  filename: string
  displayTitle: string
  mimeType?: string
  previewKind?: string
  versionNo: number
  isDirty: boolean
  saving: boolean
  autoSaveEnabled: boolean
  autoSaveStatus: AutoSaveStatus
  onToggleAutoSave: () => void
  availableModes: readonly EditorMode[]
  activeEditView: EditorMode
  onSelectEditView: (mode: EditorMode) => void
  showWidthToggle: boolean
  contentWidth: ContentWidth
  onContentWidthChange: (next: ContentWidth) => void
  collabEnabled: boolean
  collabMode: boolean
  /**
   * Optional override for whether the active document supports visual (WYSIWYG)
   * collaboration (`Y.XmlFragment("blocks")`). Defaults to Markdown/Cloud Docs.
   */
  collabSupportsVisual?: boolean
  /**
   * @deprecated Checkout locks (`domains/library/locks`) no longer gate
   * `domains/collab/engine` sessions; the collab engine enforces read-only
   * downgrades authoritatively on the server. Kept optional for caller compatibility.
   */
  isExclusivelyLockedByOther?: boolean
  onToggleCollab: () => void
  locksEnabled: boolean
  hasActiveLock: boolean
  canEdit: boolean
  canManageAcl: boolean
  editorAiEnabled: boolean
  aiAssisting: boolean
  onAiAssist: (action: 'summarize' | 'polish' | 'suggest_tags') => void
  approvalsEnabled: boolean
  onOpenSubmitApproval: () => void
  changeNote: string
  onChangeNoteChange: (next: string) => void
  onSave: () => void
  onRequestExit: () => void
  saveOptionsOpen: boolean
  onSaveOptionsOpenChange: (open: boolean) => void
}

export function EditorSessionBar({
  spaceId,
  nodeId,
  filename,
  displayTitle,
  mimeType,
  previewKind,
  versionNo,
  isDirty,
  saving,
  autoSaveEnabled,
  autoSaveStatus,
  onToggleAutoSave,
  availableModes,
  activeEditView,
  onSelectEditView,
  showWidthToggle,
  contentWidth,
  onContentWidthChange,
  collabEnabled,
  collabMode,
  collabSupportsVisual,
  onToggleCollab,
  locksEnabled,
  hasActiveLock,
  canEdit,
  canManageAcl,
  editorAiEnabled,
  aiAssisting,
  onAiAssist,
  approvalsEnabled,
  onOpenSubmitApproval,
  changeNote,
  onChangeNoteChange,
  onSave,
  onRequestExit,
  saveOptionsOpen,
  onSaveOptionsOpenChange,
}: EditorSessionBarProps) {
  const { t } = useTranslation('kanri')
  const { t: tEditor } = useTranslation('editor')
  const subheaderRoot = useLayoutPortalsStore((s) => s.subheaderRoot)
  const [noteFocusedOnce, setNoteFocusedOnce] = useState(false)

  const popoverRef = useRef<HTMLDivElement | null>(null)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const noteInputRef = useRef<HTMLInputElement | null>(null)

  const closePopoverAndRestoreFocus = useCallback(() => {
    onSaveOptionsOpenChange(false)
    window.requestAnimationFrame(() => {
      triggerRef.current?.focus()
    })
  }, [onSaveOptionsOpenChange])

  useEffect(() => {
    if (!saveOptionsOpen) {
      setNoteFocusedOnce(false)
      return
    }
    if (!noteFocusedOnce) {
      setNoteFocusedOnce(true)
      window.requestAnimationFrame(() => {
        noteInputRef.current?.focus()
      })
    }
    const handlePointerDown = (e: MouseEvent) => {
      const target = e.target as Node | null
      if (
        popoverRef.current &&
        !popoverRef.current.contains(target) &&
        triggerRef.current &&
        !triggerRef.current.contains(target)
      ) {
        onSaveOptionsOpenChange(false)
      }
    }
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        closePopoverAndRestoreFocus()
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown, true)
    return () => {
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown, true)
    }
  }, [saveOptionsOpen, noteFocusedOnce, onSaveOptionsOpenChange, closePopoverAndRestoreFocus])

  const statusMeta = (() => {
    if (collabMode) {
      return {
        dotClass: 'bg-emerald-500 animate-pulse',
        text: tEditor('sessionBar.statusLiveCollab'),
      }
    }
    if (saving) {
      return {
        dotClass: 'bg-primary animate-pulse',
        text: t('common.saving'),
      }
    }
    if (autoSaveStatus === 'saving') {
      return {
        dotClass: 'bg-amber-500 animate-pulse',
        text: tEditor('sessionBar.statusDraftSaving'),
      }
    }
    if (isDirty) {
      return {
        dotClass: 'bg-amber-500',
        text: autoSaveEnabled
          ? tEditor('sessionBar.statusUnsaved')
          : tEditor('sessionBar.statusAutoSavePaused'),
      }
    }
    return {
      dotClass: 'bg-emerald-500/80',
      text: tEditor('sessionBar.statusSynced'),
    }
  })()

  const modeOptions: Array<{
    id: EditorMode
    icon: typeof BookOpen
    shortLabel: string
    fullLabel: string
  }> = [
    {
      id: 'wysiwyg',
      icon: BookOpen,
      shortLabel: tEditor('mode.visual'),
      fullLabel: t('settings.editorModeWysiwyg'),
    },
    {
      id: 'split',
      icon: Columns2,
      shortLabel: tEditor('mode.split'),
      fullLabel: t('settings.editorModeSplit'),
    },
    {
      id: 'markdown',
      icon: FileCode2,
      shortLabel: tEditor('mode.source'),
      fullLabel: t('settings.editorModeMarkdown'),
    },
  ]

  const visibleModes = modeOptions.filter((m) => availableModes.includes(m.id))
  const hasChangeNote = changeNote.trim().length > 0
  const visualCollabSupported =
    collabSupportsVisual ??
    (previewKind === 'markdown' ||
      filename.toLowerCase().endsWith('.kdoc') ||
      resolveVisualEditorFamily(filename, mimeType) === 'markdown')
  const visualDisabledInCollab = collabMode && !visualCollabSupported

  const barContent = (
    <div
      className="flex min-h-12 w-full flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-background/95 px-3 py-1.5 backdrop-blur-sm sm:px-4"
      data-testid="editor-session-bar"
    >
      {/* Left: Document identity + dual-channel sync status */}
      <div className="flex min-w-0 items-center gap-2">
        <FileTypeIcon
          name={filename}
          mimeType={mimeType}
          previewKind={previewKind}
          className="size-4 shrink-0"
        />
        <span
          className="max-w-[140px] truncate text-sm font-semibold text-foreground sm:max-w-[240px]"
          title={filename}
        >
          {displayTitle}
        </span>
        <span className="shrink-0 rounded bg-muted-surface px-1.5 py-0.5 text-[11px] font-medium tabular-nums text-muted-foreground">
          {t('viewer.versionTag', { version: versionNo })}
        </span>
        <span
          className="hidden items-center gap-1.5 text-xs text-muted-foreground sm:inline-flex"
          role="status"
          aria-live="polite"
          data-testid="editor-save-status"
        >
          <span className={cn('size-2 shrink-0 rounded-full', statusMeta.dotClass)} aria-hidden="true" />
          <span className="whitespace-nowrap">{statusMeta.text}</span>
        </span>
      </div>

      {/* Center: Mode switcher (Visual / Split / Source) */}
      {visibleModes.length > 1 && (
        <div
          className="inline-flex h-8 items-center rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs"
          role="group"
          aria-label={t('settings.editorModeLabel')}
          data-testid="editor-mode-switcher"
        >
          {visibleModes.map((opt) => {
            const Icon = opt.icon
            const disabled = visualDisabledInCollab && opt.id === 'wysiwyg'
            const active = activeEditView === opt.id && !disabled
            return (
              <button
                key={opt.id}
                type="button"
                disabled={disabled}
                onClick={() => {
                  if (disabled) return
                  onSelectEditView(opt.id)
                }}
                title={disabled ? tEditor('sessionBar.collabVisualDisabledHint') : opt.fullLabel}
                aria-pressed={active}
                data-testid={`editor-mode-${opt.id}`}
                className={cn(
                  'inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 font-medium transition-colors',
                  active
                    ? 'bg-background text-foreground shadow-xs'
                    : 'text-muted-foreground hover:text-foreground',
                  disabled && 'cursor-not-allowed opacity-45 hover:text-muted-foreground',
                )}
              >
                <Icon className="size-3.5 shrink-0" />
                <span className="hidden md:inline">{opt.shortLabel}</span>
              </button>
            )
          })}
        </div>
      )}

      {/* Right: Focused actions */}
      <div className="flex min-w-0 shrink-0 items-center gap-1.5">
        {showWidthToggle && (
          <WikiWidthToggle width={contentWidth} onChange={onContentWidthChange} />
        )}

        {collabEnabled && (
          <Button
            type="button"
            size="sm"
            variant={collabMode ? 'default' : 'ghost'}
            onClick={onToggleCollab}
            className="h-8 gap-1.5 px-2.5 text-xs"
            data-testid="editor-collab-toggle"
          >
            {collabMode ? (
              <Radio className="size-3.5 animate-pulse" />
            ) : (
              <Users className="size-3.5" />
            )}
            <span className="hidden xl:inline">
              {collabMode ? t('collab.leaveLiveBtn') : t('collab.startLiveBtn')}
            </span>
          </Button>
        )}

        {editorAiEnabled && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={aiAssisting}
                className="h-8 gap-1.5 px-2.5 text-xs"
                data-testid="editor-ai-assist-btn"
              >
                {aiAssisting ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Sparkles className="size-3.5 text-primary" />
                )}
                <span className="hidden xl:inline">{t('ai.editorAssistLabel')}</span>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem
                className="cursor-pointer"
                onClick={() => onAiAssist('summarize')}
                data-testid="editor-ai-summarize"
              >
                {t('ai.assistSummarize')}
              </DropdownMenuItem>
              <DropdownMenuItem
                className="cursor-pointer"
                onClick={() => onAiAssist('polish')}
                data-testid="editor-ai-polish"
              >
                {t('ai.assistPolish')}
              </DropdownMenuItem>
              <DropdownMenuItem
                className="cursor-pointer"
                onClick={() => onAiAssist('suggest_tags')}
                data-testid="editor-ai-tags"
              >
                {t('ai.assistSuggestTags')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}

        {locksEnabled && !hasActiveLock && !collabMode && (
          <div className="hidden xl:flex">
            <LockBadgeBar
              spaceId={spaceId}
              nodeId={nodeId}
              canEdit={canEdit}
              canManageAcl={canManageAcl}
              compact
            />
          </div>
        )}

        {/* Low-frequency session options */}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-8 w-8 text-muted-foreground hover:text-foreground"
              aria-label={tEditor('sessionBar.moreActions')}
              data-testid="editor-more-actions-btn"
            >
              <MoreHorizontal className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-56">
            <DropdownMenuItem className="cursor-pointer justify-between" onClick={onToggleAutoSave}>
              <span>{tEditor('sessionBar.localAutoSave')}</span>
              {autoSaveEnabled && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
            {approvalsEnabled && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem className="cursor-pointer gap-2" onClick={onOpenSubmitApproval}>
                  <GitPullRequestDraft className="size-3.5" />
                  <span>{t('approvals.submitForReviewBtn')}</span>
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>

        {/* Primary action: Split Save button with change-note popover */}
        {!collabMode ? (
          <div className="relative inline-flex items-center">
            <Button
              type="button"
              size="sm"
              onClick={onSave}
              disabled={saving}
              className="h-8 gap-1.5 rounded-r-none px-3 text-xs"
              data-testid="editor-save-btn"
            >
              {saving ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Save className="size-3.5" />
              )}
              <span>{saving ? t('common.saving') : t('viewer.saveDoc')}</span>
            </Button>
            <Button
              ref={triggerRef}
              type="button"
              size="icon"
              disabled={saving}
              onClick={() => onSaveOptionsOpenChange(!saveOptionsOpen)}
              aria-expanded={saveOptionsOpen}
              aria-haspopup="dialog"
              aria-label={tEditor('sessionBar.saveOptionsAria')}
              title={tEditor('sessionBar.saveOptionsTooltip')}
              className="relative h-8 w-7 rounded-l-none border-l border-primary-foreground/20 px-0"
              data-testid="editor-save-options-btn"
            >
              <ChevronDown className="size-3.5" />
              {hasChangeNote && (
                <span
                  className="absolute right-1 top-1 size-1.5 rounded-full bg-primary-foreground"
                  aria-hidden="true"
                />
              )}
            </Button>

            {saveOptionsOpen && (
              <div
                ref={popoverRef}
                role="dialog"
                aria-label={tEditor('sessionBar.saveOptionsTitle')}
                className="absolute right-0 top-full z-50 mt-1.5 w-80 rounded-xl border border-border bg-popover p-3.5 text-popover-foreground shadow-lg animate-in fade-in-0 zoom-in-95 duration-150"
                data-testid="editor-save-options-popover"
              >
                <div className="space-y-3">
                  <div className="space-y-1">
                    <label
                      htmlFor="editor-session-change-note"
                      className="block text-xs font-medium text-foreground"
                    >
                      {tEditor('sessionBar.changeNoteLabel')}
                    </label>
                    <Input
                      id="editor-session-change-note"
                      ref={noteInputRef}
                      value={changeNote}
                      onChange={(e) => onChangeNoteChange(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.nativeEvent.isComposing || e.keyCode === 229) return
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          onSaveOptionsOpenChange(false)
                          onSave()
                        }
                      }}
                      placeholder={t('viewer.changeNotePlaceholder')}
                      aria-label={t('viewer.changeNotePlaceholder')}
                      className="h-8 text-xs"
                      data-testid="editor-change-note"
                    />
                    <p className="text-[11px] text-muted-foreground">
                      {tEditor('sessionBar.changeNoteHint')}
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border/60 pt-2.5">
                    {approvalsEnabled && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={saving}
                        onClick={() => {
                          onSaveOptionsOpenChange(false)
                          onOpenSubmitApproval()
                        }}
                        className="h-8 gap-1.5 text-xs"
                        data-testid="editor-submit-approval-btn"
                      >
                        <GitPullRequestDraft className="size-3.5" />
                        <span>{t('approvals.submitForReviewBtn')}</span>
                      </Button>
                    )}
                    <Button
                      type="button"
                      size="sm"
                      disabled={saving}
                      onClick={() => {
                        onSaveOptionsOpenChange(false)
                        onSave()
                      }}
                      className="h-8 gap-1.5 text-xs"
                      data-testid="editor-save-with-note-btn"
                    >
                      <Save className="size-3.5" />
                      <span>{tEditor('sessionBar.saveNow')}</span>
                    </Button>
                  </div>
                </div>
              </div>
            )}
          </div>
        ) : (
          approvalsEnabled && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={saving}
              onClick={onOpenSubmitApproval}
              className="h-8 gap-1.5 text-xs"
              data-testid="editor-submit-approval-btn"
            >
              <GitPullRequestDraft className="size-3.5" />
              <span>{t('approvals.submitForReviewBtn')}</span>
            </Button>
          )
        )}

        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={onRequestExit}
          className="h-8 shrink-0 gap-1 px-2.5 text-xs"
          data-testid="editor-exit-btn"
        >
          <X className="size-3.5 shrink-0" />
          <span className="hidden sm:inline">{t('viewer.exitEdit')}</span>
        </Button>
      </div>
    </div>
  )

  if (subheaderRoot) {
    return createPortal(barContent, subheaderRoot)
  }
  return barContent
}
