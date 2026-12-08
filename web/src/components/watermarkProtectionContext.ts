import { createContext, useContext } from 'react'

export interface WatermarkProtectionState {
  active: boolean
  disableDownload: boolean
  watermarkText?: string
}

export const WatermarkProtectionContext = createContext<WatermarkProtectionState>({
  active: false,
  disableDownload: false,
})

export function useWatermarkProtection(): WatermarkProtectionState {
  return useContext(WatermarkProtectionContext)
}
