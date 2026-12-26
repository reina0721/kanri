import { useAppShell } from '@kanri/app-shell'
import { Button, HoldButton, Palette, TextField, applyDerivedThemeToElement } from '@kanri/design-system'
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

export const KANRI_OKLAB_PALETTES = [
  { id: 'sakura', hex: '#f06e8e', key: 'palette.sakura' },
  { id: 'sky', hex: '#4581e1', key: 'palette.sky' },
  { id: 'violet', hex: '#9b5de5', key: 'palette.violet' },
  { id: 'mint', hex: '#3eb489', key: 'palette.mint' },
  { id: 'amber', hex: '#f59e0b', key: 'palette.amber' },
  { id: 'cyan', hex: '#199bb6', key: 'palette.cyan' },
  { id: 'coral', hex: '#ef476f', key: 'palette.coral' },
] as const

export function SettingsWorkspaceView() {
  const { locale, setLocale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k
  const [activeHex, setActiveHex] = useState<string>('#f06e8e')

  const selectPalette = (hex: string) => {
    setActiveHex(hex)
    if (typeof document !== 'undefined') {
      const isDark = document.documentElement.getAttribute('data-theme') === 'dark'
      applyDerivedThemeToElement(document.documentElement, hex, isDark)
    }
    void ports.storage.setJSON('ui:accent:v1', hex).catch(() => {})
  }

  return (
    <section style={{ maxWidth: 820, display: 'flex', flexDirection: 'column', gap: 24 }}>
      <header style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
        <Palette size={20} />
        <h1 style={{ fontSize: 22, fontWeight: 700, margin: 0 }}>{tr('settings.title')}</h1>
      </header>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10, padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
        <h2 style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>{tr('settings.paletteTitle')}</h2>
        <p style={{ fontSize: 13, margin: 0, opacity: 0.72 }}>{tr('settings.paletteDesc')}</p>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 6 }}>
          {KANRI_OKLAB_PALETTES.map(p => (
            <Button
              key={p.id}
              variant={activeHex === p.hex ? 'primary' : 'secondary'}
              shape="capsule"
              size="sm"
              onClick={() => selectPalette(p.hex)}
            >
              <span style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 999, background: p.hex, marginRight: 6 }} />
              {tr(p.key)}
            </Button>
          ))}
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10, padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
        <h2 style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>{tr('settings.languageTitle')}</h2>
        <p style={{ fontSize: 13, margin: 0, opacity: 0.72 }}>{tr('settings.languageDesc')}</p>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 6 }}>
          {([
            ['zh-Hans', '简体中文'],
            ['zh-Hant', '繁體中文'],
            ['en', 'English'],
            ['ja', '日本語'],
            ['ko', '한국어'],
          ] as const).map(([code, autonym]) => (
            <Button
              key={code}
              variant={locale === code ? 'primary' : 'secondary'}
              shape="capsule"
              size="sm"
              onClick={() => setLocale(code)}
            >
              {autonym}
            </Button>
          ))}
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10, padding: 18, borderRadius: 18, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
        <h2 style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>{tr('settings.offlineTitle')}</h2>
        <div>
          <HoldButton
            variant="primary"
            severity="danger"
            onHoldComplete={() => {
              void ports.localVault.wipeAllLocalVaultData()
            }}
          >
            {tr('settings.offlineClear')}
          </HoldButton>
        </div>
      </div>
    </section>
  )
}

export function AuthSignInView({ onSubmit }: { readonly onSubmit?: (email: string, pass: string) => void }) {
  const { locale } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  return (
    <form
      style={{ maxWidth: 400, margin: '64px auto', display: 'flex', flexDirection: 'column', gap: 14, padding: 28, borderRadius: 22, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}
      onSubmit={e => {
        e.preventDefault()
        onSubmit?.(email, password)
      }}
    >
      <h1 style={{ fontSize: 20, fontWeight: 700, margin: 0 }}>{tr('auth.signInTitle')}</h1>
      <TextField value={email} onValueChange={setEmail} placeholder={tr('auth.emailPlaceholder')} />
      <TextField type="password" value={password} onValueChange={setPassword} placeholder={tr('auth.passwordPlaceholder')} />
      <Button type="submit" variant="primary" shape="capsule">
        {tr('auth.signInAction')}
      </Button>
    </form>
  )
}
