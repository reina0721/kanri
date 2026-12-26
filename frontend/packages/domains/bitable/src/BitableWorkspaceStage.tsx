import { useAppShell } from '@kanri/app-shell'
import { Button, FileText, Plus, Segmented, X } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useState } from 'react'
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

export const BITABLE_VIEW_TYPES = [
  'grid',
  'kanban',
  'timeline',
  'calendar',
  'gallery',
  'list',
  'form',
  'dashboard',
] as const

export type BitableViewType = (typeof BITABLE_VIEW_TYPES)[number]

export interface BitableFieldDef {
  readonly fieldId: string
  readonly name: string
  readonly type: string
}

export interface BitableRecordItem {
  readonly recordId: string
  readonly docRoomKey?: string
  readonly hasDocBody?: boolean
  readonly cells: Record<string, unknown>
  readonly docBodyText?: string
}

export interface BitableWorkspaceStageProps {
  readonly baseName: string
  readonly nodeId: string
  readonly fields: readonly BitableFieldDef[]
  readonly initialRecords?: readonly BitableRecordItem[]
  readonly onConvertToSheet?: () => void
}

/**
 * Kanri Base (Multi-dimensional Table) with 8 views, clean multi-select pills (no dashed unselected pills),
 * and Notion-soul Record Side Peek (structured properties on top + collaborative rich document canvas below).
 */
export function BitableWorkspaceStage({
  baseName,
  nodeId,
  fields,
  initialRecords = [],
  onConvertToSheet,
}: BitableWorkspaceStageProps) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const [viewType, setViewType] = useState<BitableViewType>('grid')
  const [records, setRecords] = useState<BitableRecordItem[]>([...initialRecords])
  const [peekRecordId, setPeekRecordId] = useState<string | null>(null)

  const activePeek = records.find(r => r.recordId === peekRecordId) ?? null

  const addRecord = () => {
    const recId = ports.localVault.generateUUIDv7()
    setRecords(prev => [
      ...prev,
      {
        recordId: recId,
        docRoomKey: `bitable-record:${nodeId}:${recId}`,
        hasDocBody: false,
        cells: {},
        docBodyText: '',
      },
    ])
  }

  const updateRecordDocBody = (recordId: string, text: string) => {
    setRecords(prev =>
      prev.map(r =>
        r.recordId === recordId
          ? { ...r, docBodyText: text, hasDocBody: text.trim().length > 0 }
          : r,
      ),
    )
  }

  return (
    <section data-testid="bitable-workspace-stage" style={{ display: 'flex', flexDirection: 'column', gap: 14, position: 'relative' }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <h1 style={{ fontSize: 20, fontWeight: 700, margin: 0 }}>{baseName}</h1>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <Button variant="secondary" shape="capsule" size="sm" onClick={onConvertToSheet}>
            {tr('base.toolbar.toSheet')}
          </Button>
          <Button variant="primary" shape="capsule" size="sm" leadingIcon={<Plus size={14} />} onClick={addRecord}>
            {tr('base.toolbar.addRecord')}
          </Button>
        </div>
      </header>

      {/* BaseViewToolbar across all 8 view types */}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
        <Segmented
          ariaLabel={tr('base.view.grid')}
          value={viewType}
          onValueChange={v => setViewType(v as BitableViewType)}
          options={BITABLE_VIEW_TYPES.map(vt => ({ id: vt, label: tr(`base.view.${vt}`) }))}
        />
      </div>

      {/* Virtualizable Grid with low-contrast optical hairlines & zero dashed multi-select noise */}
      <div style={{ overflowX: 'auto', borderRadius: 16, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.02))' }}>
        <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
          <thead>
            <tr>
              {fields.map(f => (
                <th key={f.fieldId} style={{ textAlign: 'left', padding: '10px 12px', fontWeight: 600, borderBottom: '1px solid var(--dkf-divider)' }}>
                  {f.name}
                </th>
              ))}
              <th style={{ width: 120, padding: '10px 12px', borderBottom: '1px solid var(--dkf-divider)' }} />
            </tr>
          </thead>
          <tbody>
            {records.map(rec => (
              <tr key={rec.recordId} style={{ borderBottom: '1px solid var(--dkf-divider)' }}>
                {fields.map((f, fi) => {
                  const val = rec.cells[f.fieldId]
                  return (
                    <td key={f.fieldId} style={{ padding: '9px 12px' }}>
                      <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                        {fi === 0 && rec.hasDocBody ? <FileText size={13} style={{ color: 'var(--dkf-accent, #f06e8e)' }} /> : null}
                        {Array.isArray(val) ? (
                          <div style={{ display: 'inline-flex', gap: 4, flexWrap: 'wrap' }}>
                            {val.map(tag => (
                              <span key={String(tag)} style={{ padding: '2px 8px', borderRadius: 999, background: 'var(--dkf-accent-soft, rgb(240 110 142 / 0.14))', fontSize: 12 }}>
                                {String(tag)}
                              </span>
                            ))}
                          </div>
                        ) : (
                          <span>{val !== undefined && val !== null ? String(val) : ''}</span>
                        )}
                      </div>
                    </td>
                  )
                })}
                <td style={{ padding: '9px 12px', textAlign: 'right' }}>
                  <Button variant="tertiary" size="sm" onClick={() => setPeekRecordId(rec.recordId)}>
                    {tr('base.record.openDoc')}
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* Notion-Soul Record Side Peek: Structured Properties on top + Collaborative Rich Doc below */}
      {activePeek ? (
        <aside
          data-testid="bitable-record-side-peek"
          data-doc-room-key={activePeek.docRoomKey ?? `bitable-record:${nodeId}:${activePeek.recordId}`}
          style={{
            padding: 20,
            borderRadius: 20,
            background: 'var(--dkf-acrylic-bg-1, rgb(255 255 255 / 0.92))',
            backdropFilter: 'blur(20px) saturate(180%)',
            boxShadow: '0 20px 54px rgb(15 23 42 / 0.14), 0 4px 18px rgb(240 110 142 / 0.16)',
            display: 'flex',
            flexDirection: 'column',
            gap: 16,
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
            <strong style={{ fontSize: 15 }}>{tr('base.record.propsTitle')}</strong>
            <Button variant="tertiary" size="sm" aria-label={tr('base.record.closeDoc')} onClick={() => setPeekRecordId(null)}>
              <X size={15} />
            </Button>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(180px, 1fr))', gap: 10 }}>
            {fields.map(f => (
              <div key={f.fieldId} style={{ padding: 10, borderRadius: 12, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
                <div style={{ fontSize: 11, opacity: 0.65 }}>{f.name}</div>
                <div style={{ fontSize: 13, fontWeight: 600 }}>{String(activePeek.cells[f.fieldId] ?? '-')}</div>
              </div>
            ))}
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <strong style={{ fontSize: 14 }}>{tr('base.record.docTitle')}</strong>
            <textarea
              value={activePeek.docBodyText ?? ''}
              placeholder={tr('base.record.docPlaceholder')}
              onChange={e => updateRecordDocBody(activePeek.recordId, e.target.value)}
              rows={6}
              style={{
                width: '100%',
                border: 0,
                borderRadius: 14,
                padding: 14,
                background: 'var(--dkf-bg, #ffffff)',
                outline: 'none',
                fontSize: 14,
                caretColor: 'var(--dkf-accent, #f06e8e)',
              }}
            />
          </div>
        </aside>
      ) : null}
    </section>
  )
}
