'use client'

import { Toaster as SonnerToaster, type ToasterProps } from 'sonner'

export function Toaster(props: ToasterProps) {
  return (
    <SonnerToaster
      position="bottom-right"
      richColors
      closeButton
      toastOptions={{
        className: 'rounded-xl border border-border bg-popover text-popover-foreground shadow-lg',
      }}
      {...props}
    />
  )
}
