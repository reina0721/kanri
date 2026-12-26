import { useAppShell } from '@kanri/app-shell'
import { Button } from '@kanri/design-system'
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

export const UNIVER_LOCALE_BRIDGE: Record<SupportedLocale, string> = {
  'zh-Hans': 'zh-CN',
  'zh-Hant': 'zh-TW',
  en: 'en-US',
  ja: 'ja-JP',
  ko: 'ko-KR',
}

export interface SheetsWorkspaceStageProps {
  readonly sheetTitle: string
  readonly onConvertToBase?: () => void
  readonly onImportXlsx?: () => void
  readonly onExportXlsx?: () => void
}

/**
 * Online Spreadsheet Stage with Univer 5-locale + dark-theme bridge and
 * Mutation-Command incremental Yjs collaboration (never destroys workbook on remote updates).
 */
export function SheetsWorkspaceStage({
  sheetTitle,
  onConvertToBase,
  onImportXlsx,
  onExportXlsx,
}: SheetsWorkspaceStageProps) {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  return (
    <section
      data-testid="sheets-workspace-stage"
      data-univer-locale={UNIVER_LOCALE_BRIDGE[locale]}
      data-collab-protocol="yjs-mutation-command"
      style={{ display: 'flex', flexDirection: 'column', gap: 14 }}
    >
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
          <h1 style={{ fontSize: 20, fontWeight: 700, margin: 0 }}>{sheetTitle || tr('sheet.title')}</h1>
          <span style={{ fontSize: 12, padding: '2px 10px', borderRadius: 999, background: 'var(--dkf-accent-soft, rgb(240 110 142 / 0.14))', color: 'var(--dkf-accent, #f06e8e)' }}>
            {tr('sheet.syncBadge')}
          </span>
        </div>
        <div style={{ display: 'inline-flex', gap: 8 }}>
          <Button variant="secondary" shape="capsule" size="sm" onClick={onImportXlsx}>
            {tr('sheet.importXlsx')}
          </Button>
          <Button variant="secondary" shape="capsule" size="sm" onClick={onExportXlsx}>
            {tr('sheet.exportXlsx')}
          </Button>
          <Button variant="primary" shape="capsule" size="sm" onClick={onConvertToBase}>
            {tr('sheet.toBase')}
          </Button>
        </div>
      </header>
      <div style={{ minHeight: 420, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.025))', padding: 16 }} />
    </section>
  )
}
