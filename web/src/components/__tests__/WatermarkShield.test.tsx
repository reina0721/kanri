import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { WatermarkShield } from '@/components/WatermarkShield'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'

function ProtectionProbe() {
  const state = useWatermarkProtection()
  return (
    <div
      data-testid="protection-probe"
      data-active={String(state.active)}
      data-disable-download={String(state.disableDownload)}
    />
  )
}

describe('WatermarkShield', () => {
  beforeEach(() => {
    useSiteConfigStore.setState({
      config: structuredClone(DEFAULT_PUBLIC_SITE_CONFIG),
      loaded: true,
      loading: false,
    })
  })

  it('renders children directly when inactive', () => {
    render(
      <WatermarkShield enabled={false} disableDownload={false}>
        <div data-testid="secret-doc">Safe content</div>
        <ProtectionProbe />
      </WatermarkShield>,
    )
    expect(screen.getByTestId('secret-doc')).toBeInTheDocument()
    expect(screen.queryByTestId('watermark-shield')).not.toBeInTheDocument()
    expect(screen.getByTestId('protection-probe')).toHaveAttribute('data-active', 'false')
    expect(screen.getByTestId('protection-probe')).toHaveAttribute('data-disable-download', 'false')
  })

  it('activates watermark overlay, propagates context, and blocks context menu and Ctrl+S/P/C when download is disabled', () => {
    render(
      <WatermarkShield enabled={false} disableDownload={true} watermarkText="alice@kanri.local">
        <div data-testid="secret-doc">Confidential</div>
        <ProtectionProbe />
      </WatermarkShield>,
    )
    const shield = screen.getByTestId('watermark-shield')
    expect(shield).toHaveAttribute('data-watermark-active', 'true')
    expect(screen.getByTestId('protection-probe')).toHaveAttribute('data-active', 'true')
    expect(screen.getByTestId('protection-probe')).toHaveAttribute('data-disable-download', 'true')

    const ctxEvt = new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    fireEvent(shield, ctxEvt)
    expect(ctxEvt.defaultPrevented).toBe(true)

    for (const key of ['s', 'p', 'c']) {
      const keyEvt = new KeyboardEvent('keydown', {
        key,
        ctrlKey: true,
        bubbles: true,
        cancelable: true,
      })
      window.dispatchEvent(keyEvt)
      expect(keyEvt.defaultPrevented).toBe(true)
    }
  })

  it('uses dynamic watermark styling from siteConfig.preview', () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.watermarkOpacity = 0.28
    cfg.preview.watermarkRotationDeg = -45
    cfg.preview.watermarkFontSize = 18
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    const { container } = render(
      <WatermarkShield enabled={true} disableDownload={false} watermarkText="Bob">
        <div>Preview</div>
      </WatermarkShield>,
    )

    const overlay = container.querySelector('div[aria-hidden="true"]') as HTMLElement | null
    expect(overlay).not.toBeNull()
    expect(overlay?.style.backgroundImage).toContain(encodeURIComponent('rotate(-45'))
    expect(overlay?.style.backgroundImage).toContain(encodeURIComponent('font-size="18"'))
  })
})
