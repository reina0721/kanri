import { WatermarkShield } from '@/components/WatermarkShield'
import '@/lib/i18n'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

describe('WatermarkShield', () => {
  it('renders children directly when inactive', () => {
    render(
      <WatermarkShield enabled={false} disableDownload={false}>
        <div data-testid="secret-doc">Safe content</div>
      </WatermarkShield>,
    )
    expect(screen.getByTestId('secret-doc')).toBeInTheDocument()
    expect(screen.queryByTestId('watermark-shield')).not.toBeInTheDocument()
  })

  it('activates watermark overlay and blocks context menu when download is disabled', () => {
    render(
      <WatermarkShield enabled={false} disableDownload={true} watermarkText="alice@kanri.local">
        <div data-testid="secret-doc">Confidential</div>
      </WatermarkShield>,
    )
    const shield = screen.getByTestId('watermark-shield')
    expect(shield).toHaveAttribute('data-watermark-active', 'true')
    const evt = new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    fireEvent(shield, evt)
    expect(evt.defaultPrevented).toBe(true)
  })
})
