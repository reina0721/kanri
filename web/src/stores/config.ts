import { DEFAULT_MAX_ASSET_UPLOAD_SIZE_BYTES } from '@/lib/config'
import { create } from 'zustand'

interface ConfigState {
  maxAssetUploadSizeBytes: number
  consoleUrl: string
}

export const useConfigStore = create<ConfigState>(() => ({
  maxAssetUploadSizeBytes: DEFAULT_MAX_ASSET_UPLOAD_SIZE_BYTES,
  consoleUrl:
    (import.meta.env.VITE_CONSOLE_URL as string | undefined) || 'http://localhost:5174',
}))
