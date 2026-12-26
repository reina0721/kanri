import { useAppShell } from '@kanri/app-shell'
import { Button, ChevronLeft, ChevronRight, Radio, Sparkles, X } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useState } from 'react'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export interface PresentationSlide {
  readonly id: string
  readonly heading: string
  readonly body: string
}

export function PresentationModeOverlay({
  slides,
  onExit,
}: {
  readonly slides: readonly PresentationSlide[]
  readonly onExit: () => void
}) {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const [index, setIndex] = useState(0)
  const [laserEnabled, setLaserEnabled] = useState(false)
  const [followMeActive, setFollowMeActive] = useState(false)

  const current = slides[index] ?? { id: 'empty', heading: '', body: '' }

  return (
    <div
      data-testid="presentation-mode-overlay"
      data-laser={laserEnabled ? 'on' : 'off'}
      data-follow-me={followMeActive ? 'on' : 'off'}
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 80,
        background: 'var(--dkf-bg, #ffffff)',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        padding: 36,
      }}
    >
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <div style={{ display: 'inline-flex', gap: 8 }}>
          <Button variant={laserEnabled ? 'primary' : 'secondary'} shape="capsule" size="sm" leadingIcon={<Sparkles size={13} />} onClick={() => setLaserEnabled(v => !v)}>
            {tr('pres.laser')}
          </Button>
          <Button variant={followMeActive ? 'primary' : 'secondary'} shape="capsule" size="sm" leadingIcon={<Radio size={13} />} onClick={() => setFollowMeActive(v => !v)}>
            {tr('pres.followMe')}
          </Button>
        </div>
        <Button variant="tertiary" shape="capsule" size="sm" leadingIcon={<X size={14} />} onClick={onExit}>
          {tr('pres.exit')}
        </Button>
      </header>

      <main style={{ maxWidth: 960, margin: '0 auto', width: '100%' }}>
        <h1 style={{ fontSize: 44, fontWeight: 800, marginBottom: 20 }}>{current.heading}</h1>
        <p style={{ fontSize: 22, lineHeight: 1.65, opacity: 0.86 }}>{current.body}</p>
      </main>

      <footer style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 14 }}>
        <Button variant="secondary" shape="capsule" size="sm" leadingIcon={<ChevronLeft size={14} />} disabled={index <= 0} onClick={() => setIndex(i => Math.max(0, i - 1))}>
          {tr('pres.prev')}
        </Button>
        <span style={{ fontVariantNumeric: 'tabular-nums', fontSize: 13 }}>{`${index + 1} / ${Math.max(1, slides.length)}`}</span>
        <Button variant="secondary" shape="capsule" size="sm" trailingIcon={<ChevronRight size={14} />} disabled={index >= slides.length - 1} onClick={() => setIndex(i => Math.min(slides.length - 1, i + 1))}>
          {tr('pres.next')}
        </Button>
      </footer>
    </div>
  )
}
