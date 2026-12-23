import { cn } from '@/lib/utils'
import { NodeViewContent, NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import {
  AlertOctagon,
  AlertTriangle,
  Check,
  ChevronDown,
  Info,
  Lightbulb,
  MessageSquareWarning,
  Trash2,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

export type CalloutKind = 'note' | 'tip' | 'important' | 'warning' | 'caution'

const CALLOUT_META: Record<
  CalloutKind,
  { icon: typeof Info; shoutoutClass: string; badgeClass: string; labelKey: string }
> = {
  note: {
    icon: Info,
    shoutoutClass: 'markdown-shoutout--note',
    badgeClass: 'text-sky-700 dark:text-sky-300',
    labelKey: 'callout.note',
  },
  tip: {
    icon: Lightbulb,
    shoutoutClass: 'markdown-shoutout--tip',
    badgeClass: 'text-emerald-700 dark:text-emerald-300',
    labelKey: 'callout.tip',
  },
  important: {
    icon: MessageSquareWarning,
    shoutoutClass: 'markdown-shoutout--important',
    badgeClass: 'text-violet-700 dark:text-violet-300',
    labelKey: 'callout.important',
  },
  warning: {
    icon: AlertTriangle,
    shoutoutClass: 'markdown-shoutout--warning',
    badgeClass: 'text-amber-700 dark:text-amber-300',
    labelKey: 'callout.warning',
  },
  caution: {
    icon: AlertOctagon,
    shoutoutClass: 'markdown-shoutout--caution',
    badgeClass: 'text-rose-700 dark:text-rose-300',
    labelKey: 'callout.caution',
  },
}

const CALLOUT_KINDS: CalloutKind[] = ['note', 'tip', 'important', 'warning', 'caution']

export function CalloutNodeView({ node, updateAttributes, deleteNode }: NodeViewProps) {
  const { t } = useTranslation('editor')
  const [kindMenuOpen, setKindMenuOpen] = useState(false)
  const menuRef = useRef<HTMLDivElement | null>(null)
  const rawKind = String(node.attrs.kind || 'note').toLowerCase()
  const kind: CalloutKind = CALLOUT_KINDS.includes(rawKind as CalloutKind)
    ? (rawKind as CalloutKind)
    : 'note'
  const meta = CALLOUT_META[kind]
  const Icon = meta.icon
  const title = typeof node.attrs.title === 'string' ? node.attrs.title : ''

  useEffect(() => {
    if (!kindMenuOpen) return
    const onPointerDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setKindMenuOpen(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        setKindMenuOpen(false)
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown, true)
    }
  }, [kindMenuOpen])

  return (
    <NodeViewWrapper
      className={cn(
        'markdown-shoutout group/callout relative my-3 rounded-xl border px-4 py-3',
        meta.shoutoutClass,
      )}
      data-callout-kind={kind}
      data-testid="wysiwyg-callout-card"
    >
      <div
        contentEditable={false}
        className="mb-1.5 flex items-center justify-between gap-2 select-none"
      >
        <div className="flex min-w-0 flex-1 items-center gap-2">
          {/* Locally anchored kind picker (no Portal) so it never drifts or locks ProseMirror scroll */}
          <div ref={menuRef} className="relative">
            <button
              type="button"
              onMouseDown={(e) => {
                e.preventDefault()
                e.stopPropagation()
              }}
              onClick={() => setKindMenuOpen((v) => !v)}
              aria-expanded={kindMenuOpen}
              aria-haspopup="menu"
              className={cn(
                'inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-semibold uppercase tracking-wide transition-colors hover:bg-background/60',
                meta.badgeClass,
              )}
              data-testid="wysiwyg-callout-kind-trigger"
            >
              <Icon className="size-3.5 shrink-0" />
              <span>{t(meta.labelKey)}</span>
              <ChevronDown className="size-3 opacity-70" />
            </button>

            {kindMenuOpen && (
              <div
                role="menu"
                className="absolute left-0 top-full z-40 mt-1 w-36 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
                data-testid="wysiwyg-callout-kind-menu"
              >
                {CALLOUT_KINDS.map((k) => {
                  const KIcon = CALLOUT_META[k].icon
                  return (
                    <button
                      key={k}
                      type="button"
                      role="menuitem"
                      onMouseDown={(e) => {
                        e.preventDefault()
                        e.stopPropagation()
                      }}
                      onClick={() => {
                        updateAttributes({ kind: k })
                        setKindMenuOpen(false)
                      }}
                      className={cn(
                        'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:bg-muted',
                        k === kind && 'bg-primary/10 font-medium',
                      )}
                      data-testid={`wysiwyg-callout-kind-${k}`}
                    >
                      <span className="inline-flex items-center gap-2">
                        <KIcon className={cn('size-3.5', CALLOUT_META[k].badgeClass)} />
                        <span>{t(CALLOUT_META[k].labelKey)}</span>
                      </span>
                      {k === kind && <Check className="size-3 text-primary" />}
                    </button>
                  )
                })}
              </div>
            )}
          </div>

          <input
            type="text"
            value={title}
            onChange={(e) => updateAttributes({ title: e.target.value })}
            placeholder={t('callout.customTitlePlaceholder')}
            className="min-w-0 flex-1 bg-transparent text-xs font-medium text-foreground placeholder:text-muted-foreground/60 focus:outline-none"
            data-testid="wysiwyg-callout-title-input"
          />
        </div>

        <button
          type="button"
          onClick={() => deleteNode()}
          aria-label={t('blockHandle.delete')}
          className="rounded p-1 text-muted-foreground opacity-0 transition-opacity hover:bg-background/70 hover:text-destructive group-hover/callout:opacity-100 group-focus-within/callout:opacity-100"
        >
          <Trash2 className="size-3.5" />
        </button>
      </div>

      <NodeViewContent className="wysiwyg-callout-content text-sm" />
    </NodeViewWrapper>
  )
}
