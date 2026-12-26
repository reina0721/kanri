import { useAppShell } from '@kanri/app-shell'
import { Button } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export interface InboxActionItem {
  readonly id: string
  readonly title: string
  readonly href: string
  readonly spaceId?: string
  readonly nodeId?: string
}

export function InboxWorkspaceView({ items = [] }: { readonly items?: readonly InboxActionItem[] }) {
  const { locale, openSidePeek } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  return (
    <section data-testid="inbox-workspace-view" style={{ maxWidth: 840, display: 'flex', flexDirection: 'column', gap: 16 }}>
      <header style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
        <h1 style={{ fontSize: 22, fontWeight: 700, margin: 0 }}>{tr('inbox.title')}</h1>
        <p style={{ fontSize: 13, margin: 0, opacity: 0.72 }}>{tr('inbox.subtitle')}</p>
      </header>
      {items.length === 0 ? (
        <div style={{ padding: 32, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', textAlign: 'center', opacity: 0.75 }}>
          {tr('inbox.empty')}
        </div>
      ) : (
        items.map(it => (
          <article key={it.id} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '12px 16px', borderRadius: 14, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
            <span style={{ fontWeight: 600, fontSize: 14 }}>{it.title}</span>
            <Button variant="primary" shape="capsule" size="sm" onClick={() => openSidePeek({ title: it.title, href: it.href, suiteKind: 'doc', spaceId: it.spaceId, nodeId: it.nodeId })}>
              {tr('inbox.peek')}
            </Button>
          </article>
        ))
      )}
    </section>
  )
}
