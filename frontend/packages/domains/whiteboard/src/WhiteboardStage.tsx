import { useAppShell } from '@kanri/app-shell'
import { Button, Play } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export const EXCALIDRAW_LOCALE_BRIDGE: Record<SupportedLocale, string> = {
  'zh-Hans': 'zh-CN',
  'zh-Hant': 'zh-TW',
  en: 'en',
  ja: 'ja-JP',
  ko: 'ko-KR',
}

export function WhiteboardStage({
  boardTitle,
  onStartPresentation,
}: {
  readonly boardTitle?: string
  readonly onStartPresentation?: () => void
}) {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  return (
    <section
      data-testid="whiteboard-stage"
      data-excalidraw-lang={EXCALIDRAW_LOCALE_BRIDGE[locale]}
      data-collab-protocol="yjs-element-map"
      style={{ display: 'flex', flexDirection: 'column', gap: 14 }}
    >
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
          <h1 style={{ fontSize: 20, fontWeight: 700, margin: 0 }}>{boardTitle || tr('board.title')}</h1>
          <span style={{ fontSize: 12, padding: '2px 10px', borderRadius: 999, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.04))' }}>
            {tr('board.casBadge')}
          </span>
        </div>
        <div style={{ display: 'inline-flex', gap: 8 }}>
          <Button variant="secondary" shape="capsule" size="sm" leadingIcon={<Play size={13} />} onClick={onStartPresentation}>
            {tr('board.present')}
          </Button>
          <Button variant="tertiary" shape="capsule" size="sm">
            {tr('board.exportSvg')}
          </Button>
        </div>
      </header>
      <div style={{ minHeight: 440, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.025))' }} />
    </section>
  )
}
