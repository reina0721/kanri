import { cn } from '@/lib/utils'
import { useEffect } from 'react'

export interface DockedSidePanelProps {
  open: boolean
  onClose: () => void
  widthClassName?: string
  className?: string
  'data-testid'?: string
  'aria-label'?: string
  children: React.ReactNode
}

/**
 * Non-blocking right-docked workspace panel (Feishu-style) so users can read,
 * scroll, and edit the document side-by-side with comments, history, or AI Q&A.
 */
export function DockedSidePanel({
  open,
  onClose,
  widthClassName = 'w-full sm:w-[400px] lg:w-[440px]',
  className,
  'data-testid': testId,
  'aria-label': ariaLabel,
  children,
}: DockedSidePanelProps) {
  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        e.stopPropagation()
        onClose()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, onClose])

  if (!open) return null

  return (
    <aside
      role="complementary"
      aria-label={ariaLabel}
      data-testid={testId}
      className={cn(
        'fixed inset-y-0 right-0 z-40 flex flex-col border-l border-border/80 bg-background/98 shadow-[-8px_0_28px_-6px_rgb(15_23_42/0.12)] backdrop-blur-md dark:shadow-[-8px_0_32px_-4px_rgb(0_0_0/0.45)]',
        'top-[var(--app-header-height,55px)] h-[calc(100dvh-var(--app-header-height,55px))]',
        widthClassName,
        className,
      )}
    >
      {children}
    </aside>
  )
}
