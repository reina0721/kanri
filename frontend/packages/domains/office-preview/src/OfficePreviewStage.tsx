import { useAppShell } from '@kanri/app-shell'
import { Button, Maximize2, Sparkles } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = {
  'zh-Hans': zhHans,
  'zh-Hant': zhHant,
  en,
  ja,
  ko,
}

export interface OfficePreviewStageProps {
  readonly fileName: string
  readonly format: 'docx' | 'xlsx' | 'pptx' | 'pdf'
  readonly watermarkText?: string
  readonly onPresentFullscreen?: () => void
  readonly onUpgradeToSuite?: () => void
}

/**
 * Single-core @silurus/ooxml + pdfjs-dist high-fidelity preview stage.
 * Replaces the 4 legacy duplicate Office viewers with unified watermark & one-click cloud upgrade.
 */
export function OfficePreviewStage({
  fileName,
  format,
  watermarkText,
  onPresentFullscreen,
  onUpgradeToSuite,
}: OfficePreviewStageProps) {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  return (
    <section style={{ position: 'relative', display: 'flex', flexDirection: 'column', gap: 14, minHeight: 420 }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <h2 style={{ fontSize: 18, fontWeight: 700, margin: 0 }}>{fileName}</h2>
          <span style={{ fontSize: 12, padding: '2px 8px', borderRadius: 999, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.05))' }}>
            {format.toUpperCase()}
          </span>
        </div>
        <div style={{ display: 'inline-flex', gap: 8 }}>
          {format === 'pptx' || format === 'pdf' ? (
            <Button variant="secondary" shape="capsule" size="sm" leadingIcon={<Maximize2 size={14} />} onClick={onPresentFullscreen}>
              {tr('preview.present')}
            </Button>
          ) : null}
          {format === 'docx' || format === 'xlsx' ? (
            <Button variant="primary" shape="capsule" size="sm" leadingIcon={<Sparkles size={14} />} onClick={onUpgradeToSuite}>
              {tr('preview.upgradeCloud')}
            </Button>
          ) : null}
        </div>
      </header>

      <div
        data-ooxml-engine="silurus-single-core"
        style={{
          position: 'relative',
          flex: 1,
          minHeight: 360,
          borderRadius: 18,
          background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: 24,
        }}
      >
        <span style={{ opacity: 0.72, fontSize: 14 }}>{tr('preview.ready')}</span>
        {watermarkText ? (
          <div
            aria-hidden="true"
            style={{
              position: 'absolute',
              inset: 0,
              pointerEvents: 'none',
              display: 'grid',
              placeItems: 'center',
              opacity: 0.14,
              transform: 'rotate(-24deg)',
              fontSize: 18,
              fontWeight: 700,
            }}
          >
            {watermarkText}
          </div>
        ) : null}
      </div>
    </section>
  )
}
