import { useAppShell } from '@kanri/app-shell'
import { Button, TextField, Sparkles } from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useState } from 'react'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'

const DICTS: Record<SupportedLocale, Record<string, string>> = { 'zh-Hans': zhHans, 'zh-Hant': zhHant, en, ja, ko }

export interface AIAgentWorkspaceProps {
  readonly modelConfigured?: boolean
  readonly consoleUrl?: string
}

export function AIAgentWorkspace({ modelConfigured = false, consoleUrl = '/console' }: AIAgentWorkspaceProps) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const [prompt, setPrompt] = useState('')

  return (
    <section data-testid="ai-agent-workspace" style={{ maxWidth: 880, display: 'flex', flexDirection: 'column', gap: 20 }}>
      <header style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <Sparkles size={20} style={{ color: 'var(--dkf-accent, #f06e8e)' }} />
          <h1 style={{ fontSize: 24, fontWeight: 800, margin: 0 }}>{tr('ai.title')}</h1>
        </div>
        <p style={{ fontSize: 13, margin: 0, opacity: 0.72 }}>{tr('ai.subtitle')}</p>
      </header>

      {!modelConfigured ? (
        <div style={{ padding: 28, borderRadius: 22, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', display: 'flex', flexDirection: 'column', gap: 10 }}>
          <h2 style={{ fontSize: 17, fontWeight: 700, margin: 0 }}>{tr('ai.unconfiguredTitle')}</h2>
          <p style={{ fontSize: 13, margin: 0, opacity: 0.76 }}>{tr('ai.unconfiguredDesc')}</p>
          <div>
            <Button variant="primary" shape="capsule" size="sm" onClick={() => ports.navigation.openExternal(consoleUrl)}>
              {tr('ai.openConsole')}
            </Button>
          </div>
        </div>
      ) : (
        <div style={{ display: 'flex', gap: 8 }}>
          <TextField value={prompt} onValueChange={setPrompt} placeholder={tr('ai.askPlaceholder')} />
          <Button variant="primary" shape="capsule">
            {tr('ai.send')}
          </Button>
        </div>
      )}

      <div style={{ padding: 20, borderRadius: 20, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
        <strong style={{ fontSize: 14 }}>{tr('ai.mcpTitle')}</strong>
        <Button
          variant="secondary"
          shape="capsule"
          size="sm"
          onClick={() => void ports.clipboard.writeText(JSON.stringify({ mcpServers: { kanri: { url: '/api/v1/mcp' } } }, null, 2))}
        >
          {tr('ai.mcpCopy')}
        </Button>
      </div>
    </section>
  )
}
