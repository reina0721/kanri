import { useAppShell } from '@kanri/app-shell'
import { Button, Play, Plus, Segmented } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useState } from 'react'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export interface MindNodeItem {
  readonly id: string
  readonly text: string
  readonly depth: number
}

export function MindNoteStudio({
  title,
  initialNodes = [{ id: 'root', text: 'Kanri', depth: 0 }],
  onConvertToDoc,
  onStartPresentation,
}: {
  readonly title?: string
  readonly initialNodes?: readonly MindNodeItem[]
  readonly onConvertToDoc?: (nodes: readonly MindNodeItem[]) => void
  readonly onStartPresentation?: (nodes: readonly MindNodeItem[]) => void
}) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const [viewMode, setViewMode] = useState<'outline' | 'map' | 'dual'>('dual')
  const [nodes, setNodes] = useState<MindNodeItem[]>([...initialNodes])

  const addBranch = () => {
    setNodes(prev => [...prev, { id: ports.localVault.generateUUIDv7(), text: `${tr('mind.addBranch')} ${prev.length}`, depth: 1 }])
  }

  return (
    <section data-testid="mindnote-studio" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <h1 style={{ fontSize: 20, fontWeight: 700, margin: 0 }}>{title || tr('mind.title')}</h1>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <Segmented
            ariaLabel={tr('mind.title')}
            value={viewMode}
            onValueChange={v => setViewMode(v as 'outline' | 'map' | 'dual')}
            options={[
              { id: 'outline', label: tr('mind.mode.outline') },
              { id: 'map', label: tr('mind.mode.map') },
              { id: 'dual', label: tr('mind.mode.dual') },
            ]}
          />
          <Button variant="secondary" shape="capsule" size="sm" leadingIcon={<Play size={13} />} onClick={() => onStartPresentation?.(nodes)}>
            {tr('mind.present')}
          </Button>
          <Button variant="primary" shape="capsule" size="sm" onClick={() => onConvertToDoc?.(nodes)}>
            {tr('mind.toDoc')}
          </Button>
        </div>
      </header>

      <div style={{ display: 'grid', gridTemplateColumns: viewMode === 'dual' ? '1fr 1fr' : '1fr', gap: 14 }}>
        {viewMode !== 'map' ? (
          <div style={{ padding: 16, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.03))', display: 'flex', flexDirection: 'column', gap: 8 }}>
            {nodes.map(n => (
              <div key={n.id} style={{ paddingLeft: n.depth * 20, display: 'flex', alignItems: 'center', gap: 8 }}>
                <span style={{ width: 6, height: 6, borderRadius: 999, background: 'var(--dkf-accent, #f06e8e)' }} />
                <input
                  value={n.text}
                  onChange={e => setNodes(prev => prev.map(item => (item.id === n.id ? { ...item, text: e.target.value } : item)))}
                  style={{ border: 0, background: 'transparent', outline: 'none', flex: 1, fontSize: 14 }}
                />
              </div>
            ))}
            <div>
              <Button variant="tertiary" size="sm" leadingIcon={<Plus size={13} />} onClick={addBranch}>
                {tr('mind.addBranch')}
              </Button>
            </div>
          </div>
        ) : null}

        {viewMode !== 'outline' ? (
          <div style={{ padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.025))', display: 'flex', flexDirection: 'column', gap: 10 }}>
            {nodes.map(n => (
              <div
                key={n.id}
                style={{
                  marginLeft: n.depth * 28,
                  padding: '8px 14px',
                  borderRadius: 12,
                  background: n.depth === 0 ? 'var(--dkf-accent-soft, rgb(240 110 142 / 0.16))' : 'var(--dkf-bg, #ffffff)',
                  fontWeight: n.depth === 0 ? 700 : 500,
                  fontSize: 14,
                  alignSelf: 'flex-start',
                }}
              >
                {n.text}
              </div>
            ))}
          </div>
        ) : null}
      </div>
    </section>
  )
}
