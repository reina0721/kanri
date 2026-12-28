'use client'

import { useMemo } from 'react'
import { useBootstrap } from '@/providers/AppProviders'
import { extractPreviewSiteConfig } from './fileCapabilities'
import type { PreviewSiteConfig } from './types'

export function usePreviewSiteConfig(): PreviewSiteConfig {
  const { siteConfig } = useBootstrap()
  return useMemo(() => extractPreviewSiteConfig(siteConfig.preview), [siteConfig.preview])
}

export function useSearchDebounceMs(): number {
  const { siteConfig } = useBootstrap()
  return siteConfig.portal.searchDebounceMs || 250
}
