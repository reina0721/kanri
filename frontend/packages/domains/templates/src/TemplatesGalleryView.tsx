import { useAppShell } from '@kanri/app-shell'
import { Button } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export const BUILTIN_SUITE_TEMPLATES = [
  { id: 'doc-prd', suite: 'doc' },
  { id: 'doc-rfc', suite: 'doc' },
  { id: 'doc-meeting', suite: 'doc' },
  { id: 'form-nps', suite: 'form' },
  { id: 'form-intake', suite: 'form' },
  { id: 'form-event', suite: 'form' },
  { id: 'base-roadmap', suite: 'bitable' },
  { id: 'base-crm', suite: 'bitable' },
  { id: 'base-bugs', suite: 'bitable' },
  { id: 'sheet-budget', suite: 'sheet' },
  { id: 'sheet-okr', suite: 'sheet' },
  { id: 'sheet-inventory', suite: 'sheet' },
  { id: 'board-arch', suite: 'whiteboard' },
  { id: 'board-journey', suite: 'whiteboard' },
  { id: 'board-retro', suite: 'whiteboard' },
  { id: 'mind-brainstorm', suite: 'mindnote' },
  { id: 'mind-strategy', suite: 'mindnote' },
  { id: 'mind-study', suite: 'mindnote' },
] as const

export function TemplatesGalleryView({ onUseTemplate }: { readonly onUseTemplate?: (id: string) => void }) {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  return (
    <section data-testid="templates-gallery-view" style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
      <header style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
        <h1 style={{ fontSize: 22, fontWeight: 700, margin: 0 }}>{tr('tpl.title')}</h1>
        <p style={{ fontSize: 13, margin: 0, opacity: 0.72 }}>{tr('tpl.subtitle')}</p>
      </header>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: 12 }}>
        {BUILTIN_SUITE_TEMPLATES.map(tpl => (
          <article key={tpl.id} style={{ padding: 16, borderRadius: 16, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 12 }}>
            <strong style={{ fontSize: 14 }}>{tr(`tpl.item.${tpl.id}`)}</strong>
            <Button variant="primary" shape="capsule" size="sm" onClick={() => onUseTemplate?.(tpl.id)}>
              {tr('tpl.use')}
            </Button>
          </article>
        ))}
      </div>
    </section>
  )
}
