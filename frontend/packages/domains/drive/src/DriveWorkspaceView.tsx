import { useAppShell } from '@kanri/app-shell'
import { Button, FileText, FolderOpen, Sparkles, Upload } from '@kanri/design-system'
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

export interface DriveFileItem {
  readonly nodeId: string
  readonly name: string
  readonly kind: 'folder' | 'file'
  readonly sizeBytes: number
  readonly mimeType?: string
  readonly convertibleSuite?: 'doc' | 'bitable' | 'sheet'
}

export interface DriveWorkspaceViewProps {
  readonly items?: readonly DriveFileItem[]
  readonly onUpgradeToSuite?: (item: DriveFileItem) => void
  readonly onUploadClick?: () => void
  readonly onRevealLocalFolder?: () => void
}

export function DriveWorkspaceView({
  items = [],
  onUpgradeToSuite,
  onUploadClick,
  onRevealLocalFolder,
}: DriveWorkspaceViewProps) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  return (
    <section style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          <h1 style={{ fontSize: 22, fontWeight: 700, margin: 0 }}>{tr('drive.title')}</h1>
          <p style={{ fontSize: 13, margin: 0, opacity: 0.72 }}>{tr('drive.subtitle')}</p>
        </div>
        <div style={{ display: 'inline-flex', gap: 8 }}>
          {ports.windowChrome.isDesktopHost ? (
            <Button variant="secondary" shape="capsule" size="sm" onClick={onRevealLocalFolder}>
              {tr('drive.openLocalSyncFolder')}
            </Button>
          ) : null}
          <Button variant="primary" shape="capsule" size="sm" leadingIcon={<Upload size={14} />} onClick={onUploadClick}>
            {tr('drive.upload')}
          </Button>
        </div>
      </header>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        {items.length === 0 ? (
          <div style={{ padding: 36, borderRadius: 18, textAlign: 'center', background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', opacity: 0.78 }}>
            {tr('drive.empty')}
          </div>
        ) : (
          items.map(item => (
            <article
              key={item.nodeId}
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                padding: '12px 16px',
                borderRadius: 14,
                background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))',
              }}
            >
              <div style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
                {item.kind === 'folder' ? <FolderOpen size={16} /> : <FileText size={16} />}
                <span style={{ fontWeight: 600, fontSize: 14 }}>{item.name}</span>
                {item.kind === 'file' ? (
                  <span style={{ fontSize: 12, opacity: 0.6, fontVariantNumeric: 'tabular-nums' }}>
                    {`${Math.max(1, Math.round(item.sizeBytes / 1024))} KB`}
                  </span>
                ) : null}
              </div>
              {item.convertibleSuite ? (
                <Button
                  variant="primary"
                  shape="capsule"
                  size="sm"
                  leadingIcon={<Sparkles size={13} />}
                  onClick={() => onUpgradeToSuite?.(item)}
                >
                  {tr('drive.upgradeToSuite')}
                </Button>
              ) : null}
            </article>
          ))
        )}
      </div>
    </section>
  )
}
