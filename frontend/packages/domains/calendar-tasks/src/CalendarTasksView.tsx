import { useAppShell } from '@kanri/app-shell'
import { Button, Segmented } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useState } from 'react'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export function CalendarWorkspaceView() {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k
  const [view, setView] = useState<'month' | 'week' | 'agenda'>('month')

  return (
    <section data-testid="calendar-workspace-view" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <h1 style={{ fontSize: 22, fontWeight: 700, margin: 0 }}>{tr('cal.title')}</h1>
        <Segmented
          ariaLabel={tr('cal.title')}
          value={view}
          onValueChange={v => setView(v as 'month' | 'week' | 'agenda')}
          options={[
            { id: 'month', label: tr('cal.month') },
            { id: 'week', label: tr('cal.week') },
            { id: 'agenda', label: tr('cal.agenda') },
          ]}
        />
      </header>
      <div style={{ minHeight: 380, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.03))' }} />
    </section>
  )
}

export function TasksWorkspaceView() {
  const { locale, openSidePeek } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k
  const [mode, setMode] = useState<'list' | 'board'>('list')

  return (
    <section data-testid="tasks-workspace-view" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <h1 style={{ fontSize: 22, fontWeight: 700, margin: 0 }}>{tr('tasks.title')}</h1>
        <Segmented
          ariaLabel={tr('tasks.title')}
          value={mode}
          onValueChange={v => setMode(v as 'list' | 'board')}
          options={[
            { id: 'list', label: tr('tasks.list') },
            { id: 'board', label: tr('tasks.board') },
          ]}
        />
      </header>
      <div style={{ padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.03))' }}>
        <Button
          variant="tertiary"
          size="sm"
          onClick={() => openSidePeek({ title: tr('tasks.openSource'), href: '/tasks', suiteKind: 'doc' })}
        >
          {tr('tasks.openSource')}
        </Button>
      </div>
    </section>
  )
}
