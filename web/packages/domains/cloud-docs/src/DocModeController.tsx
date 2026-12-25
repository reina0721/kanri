import * as React from 'react'
import { Check, Cloud, CloudOff, Edit3, Eye, GitPullRequestDraft, Pin, RefreshCw, Save } from 'lucide-react'

export type DocLifecycleMode = 'editing' | 'suggesting' | 'viewing'
export type DocSyncPulse = 'idle' | 'syncing' | 'saved' | 'offline'

export interface DocModeControllerProps {
  mode: DocLifecycleMode
  canEdit: boolean
  canSuggest: boolean
  syncPulse: DocSyncPulse
  formatBarPinned: boolean
  approvalDraftBranch?: boolean
  onModeChange: (next: DocLifecycleMode) => void
  onTogglePinFormatBar: () => void
  onCreateMilestone: () => void
  onSubmitApproval?: () => void
  labels: {
    editing: string
    suggesting: string
    viewing: string
    syncing: string
    saved: string
    offline: string
    pinFormatBar: string
    unpinFormatBar: string
    milestoneTooltip: string
    submitApproval: string
  }
}

export function DocModeController({
  mode,
  canEdit,
  canSuggest,
  syncPulse,
  formatBarPinned,
  approvalDraftBranch,
  onModeChange,
  onTogglePinFormatBar,
  onCreateMilestone,
  onSubmitApproval,
  labels,
}: DocModeControllerProps) {
  const options: Array<{ id: DocLifecycleMode; label: string; icon: React.ReactNode; disabled?: boolean }> = [
    { id: 'editing', label: labels.editing, icon: <Edit3 className="h-3.5 w-3.5" />, disabled: !canEdit },
    { id: 'suggesting', label: labels.suggesting, icon: <GitPullRequestDraft className="h-3.5 w-3.5" />, disabled: !canSuggest },
    { id: 'viewing', label: labels.viewing, icon: <Eye className="h-3.5 w-3.5" /> },
  ]

  return (
    <div className="flex flex-wrap items-center gap-2">
      <div
        role="radiogroup"
        aria-label={labels.editing}
        className="inline-flex items-center rounded-full bg-[var(--secondary)] p-0.5 shadow-inner"
      >
        {options.map((opt) => {
          const active = mode === opt.id
          return (
            <button
              key={opt.id}
              type="button"
              role="radio"
              aria-checked={active}
              disabled={opt.disabled}
              onClick={() => onModeChange(opt.id)}
              className={[
                'kanri-tactile inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium transition-all cursor-pointer',
                active
                  ? 'bg-[var(--card)] text-[var(--foreground)] shadow-sm'
                  : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                opt.disabled ? 'opacity-40 pointer-events-none' : '',
              ].join(' ')}
            >
              {opt.icon}
              <span>{opt.label}</span>
            </button>
          )
        })}
      </div>

      <span className="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs text-[var(--muted-foreground)]">
        {syncPulse === 'syncing' && (
          <>
            <RefreshCw className="h-3 w-3 animate-spin text-[var(--primary)]" />
            <span>{labels.syncing}</span>
          </>
        )}
        {syncPulse === 'saved' && (
          <>
            <Check className="h-3 w-3 text-emerald-500" />
            <span>{labels.saved}</span>
          </>
        )}
        {syncPulse === 'offline' && (
          <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 text-amber-700 dark:text-amber-300">
            <CloudOff className="h-3 w-3" />
            <span>{labels.offline}</span>
          </span>
        )}
        {syncPulse === 'idle' && <Cloud className="h-3.5 w-3.5 opacity-60" />}
      </span>

      {canEdit && mode !== 'viewing' && (
        <>
          <button
            type="button"
            onClick={onTogglePinFormatBar}
            title={formatBarPinned ? labels.unpinFormatBar : labels.pinFormatBar}
            aria-label={formatBarPinned ? labels.unpinFormatBar : labels.pinFormatBar}
            aria-pressed={formatBarPinned}
            className={[
              'kanri-tactile inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-full transition-colors',
              formatBarPinned
                ? 'bg-[var(--accent)] text-[var(--accent-foreground)]'
                : 'text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]',
            ].join(' ')}
          >
            <Pin className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={onCreateMilestone}
            title={labels.milestoneTooltip}
            aria-label={labels.milestoneTooltip}
            className="kanri-tactile inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
          >
            <Save className="h-3.5 w-3.5" />
          </button>
        </>
      )}

      {approvalDraftBranch && onSubmitApproval && (
        <button
          type="button"
          onClick={onSubmitApproval}
          className="kanri-tactile inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-full bg-[var(--primary)] px-3 text-xs font-medium text-[var(--primary-foreground)] shadow-sm"
        >
          <GitPullRequestDraft className="h-3.5 w-3.5" />
          <span>{labels.submitApproval}</span>
        </button>
      )}
    </div>
  )
}
