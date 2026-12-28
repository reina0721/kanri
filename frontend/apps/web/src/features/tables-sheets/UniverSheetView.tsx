'use client'

import './i18n'

import { lazyClient } from '@/lib/lazy'
import { Loader2 } from 'lucide-react'
import type { UniverSheetViewProps } from './UniverSheetCanvas'

export type { UniverSheetViewProps }

const UniverSheetCanvasClient = lazyClient(() => import('./UniverSheetCanvas'), {
  loading: () => (
    <div className="flex h-[calc(100vh-3.5rem)] min-h-[540px] isolate items-center justify-center bg-background [contain:layout_style]">
      <Loader2 className="size-6 animate-spin text-muted-foreground" />
    </div>
  ),
})

export function UniverSheetView(props: UniverSheetViewProps) {
  return (
    <div className="isolate [contain:layout_style]">
      <UniverSheetCanvasClient {...props} />
    </div>
  )
}
