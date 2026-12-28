'use client'

import React from 'react'
import { lazyClient } from '@/lib/lazy'
import { Loader2 } from 'lucide-react'
import type { SpaceNode } from '@/lib/api'
import '../i18n'

export interface ExcalidrawBoardViewProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
}

const ExcalidrawCanvasDynamic = lazyClient(() => import('./ExcalidrawCanvas'), {
  loading: () => (
    <div className="flex h-[72vh] min-h-[560px] items-center justify-center rounded-2xl border bg-card">
      <Loader2 className="size-6 animate-spin text-muted-foreground" />
    </div>
  ),
})

export function ExcalidrawBoardView({
  spaceId,
  node,
  readOnly = false,
}: ExcalidrawBoardViewProps) {
  return <ExcalidrawCanvasDynamic spaceId={spaceId} node={node} readOnly={readOnly} />
}
