import { TooltipWrapper } from '@/components/TooltipWrapper'
import { Button } from '@kanri/design-system/office'
import { useAppMode } from '@/lib/useAppMode'
import { useIsMobile } from '@/lib/useIsMobile'
import { Moon, Sun } from 'lucide-react'
import { useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { useDesignModeStore } from './designmode'

function useSystemPrefersDark(): boolean {
  return useSyncExternalStore(
    (cb) => {
      if (typeof window === 'undefined' || !window.matchMedia) return () => {}
      const mq = window.matchMedia('(prefers-color-scheme: dark)')
      mq.addEventListener('change', cb)
      return () => mq.removeEventListener('change', cb)
    },
    () =>
      typeof window !== 'undefined' &&
      Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches),
    () => false,
  )
}

export default function DesignToggle() {
  const { t } = useTranslation('viewer')
  const mode = useDesignModeStore((s) => s.mode)
  const setMode = useDesignModeStore((s) => s.setMode)
  const systemDark = useSystemPrefersDark()
  const isMobile = useIsMobile()
  const appMode = useAppMode()

  if (isMobile && appMode === 'edit') return null

  const effectiveDark = mode === 'dark' || (mode === 'system' && systemDark)
  const label = effectiveDark
    ? t('designToggle.switchToLight')
    : t('designToggle.switchToDark')

  return (
    <TooltipWrapper label={label} align="center">
      <Button
        variant="outline"
        size="icon"
        aria-label={label}
        onClick={() => {
          setMode(effectiveDark ? 'light' : 'dark', true)
        }}
      >
        {effectiveDark ? <Sun className="size-4" /> : <Moon className="size-4" />}
      </Button>
    </TooltipWrapper>
  )
}
