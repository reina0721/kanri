import type React from 'react'
import { Drawer } from 'vaul'

export interface MobileDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  children: React.ReactNode
}

/**
 * Finger-tracking left-edge mobile navigation drawer built on Vaul.
 * Supports smooth swipe-to-dismiss with frosted backdrop and screen-reader title.
 */
export function MobileDrawer({
  open,
  onOpenChange,
  title,
  children,
}: MobileDrawerProps) {
  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange} direction="left">
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 z-50 bg-black/35 backdrop-blur-xs" />
        <Drawer.Content
          aria-label={title}
          className="fixed inset-y-0 left-0 z-50 flex h-full w-[min(320px,88vw)] flex-col overflow-hidden border-r border-sidebar-border bg-sidebar shadow-2xl outline-none"
        >
          <Drawer.Title className="sr-only">{title}</Drawer.Title>
          <div className="flex h-full min-h-0 flex-1 overflow-hidden">{children}</div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  )
}
