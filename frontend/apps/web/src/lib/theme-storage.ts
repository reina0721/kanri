export type ThemeMode = 'light' | 'dark' | 'system'
export type AccentPreset = 'blue' | 'sakura' | 'violet' | 'emerald' | 'amber'
export type AccentSelection = AccentPreset | 'custom'
export type SupportedLocaleCode = 'zh-Hans' | 'zh-Hant' | 'en' | 'ja' | 'ko'

export const THEME_STORAGE_KEYS = {
  themeMode: 'kanri-theme-mode',
  accentColor: 'kanri-accent-color',
  accentCustom: 'kanri-accent-custom',
  reducedMotion: 'kanri-reduced-motion',
  locale: 'kanri-locale',
  editorMode: 'kanri-editor-mode',
  activeSpaceId: 'kanri-active-space-id',
  sidebarCollapsed: 'kanri-sidebar-collapsed',
} as const

export const LEGACY_THEME_STORAGE_KEYS = {
  themeMode: 'kanri-theme',
  accentColor: 'kanri-accent',
} as const

export const ACCENT_PRESETS: Array<{ id: AccentPreset; swatch: string }> = [
  { id: 'blue', swatch: '#3370ff' },
  { id: 'sakura', swatch: '#e8567f' },
  { id: 'violet', swatch: '#7c3aed' },
  { id: 'emerald', swatch: '#059669' },
  { id: 'amber', swatch: '#d97706' },
]

export const VALID_ACCENT_PRESETS: readonly AccentPreset[] = [
  'blue',
  'sakura',
  'violet',
  'emerald',
  'amber',
]

export const VALID_LOCALES: readonly SupportedLocaleCode[] = [
  'zh-Hans',
  'zh-Hant',
  'en',
  'ja',
  'ko',
]

const HEX_COLOR_RE = /^#?[0-9a-f]{6}$/i
const CUSTOM_ACCENT_STYLE_ATTR = 'data-kanri-custom-accent'

export function normalizeHexColor(raw: string | null | undefined): string | null {
  if (!raw) return null
  const trimmed = raw.trim()
  if (!HEX_COLOR_RE.test(trimmed)) return null
  return trimmed.startsWith('#') ? trimmed.toLowerCase() : `#${trimmed.toLowerCase()}`
}

export function isValidThemeMode(value: string | null | undefined): value is ThemeMode {
  return value === 'light' || value === 'dark' || value === 'system'
}

export function isValidAccentPreset(value: string | null | undefined): value is AccentPreset {
  return Boolean(value && (VALID_ACCENT_PRESETS as readonly string[]).includes(value))
}

export function isValidAccentSelection(value: string | null | undefined): value is AccentSelection {
  return value === 'custom' || isValidAccentPreset(value)
}

export function isValidLocaleCode(value: string | null | undefined): value is SupportedLocaleCode {
  return Boolean(value && (VALID_LOCALES as readonly string[]).includes(value))
}

/**
 * Migrates legacy storage keys (`kanri-theme` -> `kanri-theme-mode`,
 * `kanri-accent` -> `kanri-accent-color`, reduced-motion `'1'` -> `'true'`).
 * Safe to invoke multiple times; no-ops if keys are already migrated.
 */
export function migrateLegacyThemeStorage(storage?: Storage): void {
  const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : undefined)
  if (!store) return
  try {
    if (!store.getItem(THEME_STORAGE_KEYS.themeMode)) {
      const legacyTheme = store.getItem(LEGACY_THEME_STORAGE_KEYS.themeMode)
      if (isValidThemeMode(legacyTheme)) {
        store.setItem(THEME_STORAGE_KEYS.themeMode, legacyTheme)
      }
      if (legacyTheme !== null) {
        store.removeItem(LEGACY_THEME_STORAGE_KEYS.themeMode)
      }
    }

    if (!store.getItem(THEME_STORAGE_KEYS.accentColor)) {
      const legacyAccent = store.getItem(LEGACY_THEME_STORAGE_KEYS.accentColor)
      if (isValidAccentSelection(legacyAccent)) {
        store.setItem(THEME_STORAGE_KEYS.accentColor, legacyAccent)
      }
      if (legacyAccent !== null) {
        store.removeItem(LEGACY_THEME_STORAGE_KEYS.accentColor)
      }
    }

    const rawReduced = store.getItem(THEME_STORAGE_KEYS.reducedMotion)
    if (rawReduced === '1') {
      store.setItem(THEME_STORAGE_KEYS.reducedMotion, 'true')
    } else if (rawReduced === '0') {
      store.setItem(THEME_STORAGE_KEYS.reducedMotion, 'false')
    }
  } catch {
    // ignore storage access errors in private browsing or sandboxed contexts
  }
}

export interface StoredThemePreferences {
  themeMode: ThemeMode
  accentColor: AccentSelection
  customAccentHex: string | null
  reducedMotion: boolean
  locale: SupportedLocaleCode | null
}

export function readStoredThemePreferences(storage?: Storage): StoredThemePreferences {
  const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : undefined)
  if (!store) {
    return {
      themeMode: 'light',
      accentColor: 'blue',
      customAccentHex: null,
      reducedMotion: false,
      locale: null,
    }
  }

  migrateLegacyThemeStorage(store)

  try {
    const rawTheme = store.getItem(THEME_STORAGE_KEYS.themeMode)
    const rawAccent = store.getItem(THEME_STORAGE_KEYS.accentColor)
    const rawCustomHex = normalizeHexColor(store.getItem(THEME_STORAGE_KEYS.accentCustom))
    const rawReduced = store.getItem(THEME_STORAGE_KEYS.reducedMotion)
    const rawLocale = store.getItem(THEME_STORAGE_KEYS.locale)

    const themeMode: ThemeMode = isValidThemeMode(rawTheme) ? rawTheme : 'light'
    const accentColor: AccentSelection =
      rawAccent === 'custom' && rawCustomHex
        ? 'custom'
        : isValidAccentPreset(rawAccent)
          ? rawAccent
          : 'blue'
    const reducedMotion = rawReduced === 'true' || rawReduced === '1'
    const locale = isValidLocaleCode(rawLocale) ? rawLocale : null

    return {
      themeMode,
      accentColor,
      customAccentHex: rawCustomHex,
      reducedMotion,
      locale,
    }
  } catch {
    return {
      themeMode: 'light',
      accentColor: 'blue',
      customAccentHex: null,
      reducedMotion: false,
      locale: null,
    }
  }
}

function srgbToLinear(c: number): number {
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

function hexToRgbBytes(hex: string): [number, number, number] {
  const clean = hex.slice(1)
  return [
    Number.parseInt(clean.slice(0, 2), 16),
    Number.parseInt(clean.slice(2, 4), 16),
    Number.parseInt(clean.slice(4, 6), 16),
  ]
}

function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgbBytes(hex)
  return (
    0.2126 * srgbToLinear(r / 255) +
    0.7152 * srgbToLinear(g / 255) +
    0.0722 * srgbToLinear(b / 255)
  )
}

function syncCustomAccentStyle(doc: Document, customHex: string | null): void {
  const existing = doc.head?.querySelector<HTMLStyleElement>(`style[${CUSTOM_ACCENT_STYLE_ATTR}="true"]`)
  if (!customHex) {
    existing?.remove()
    return
  }

  const [r, g, b] = hexToRgbBytes(customHex)
  const onAccent = relativeLuminance(customHex) > 0.42 ? '#18181b' : '#ffffff'
  const cssText = [
    `:root[data-accent="custom"] {`,
    `  --primary: ${customHex};`,
    `  --primary-foreground: ${onAccent};`,
    `  --ring: ${customHex};`,
    `  --accent: color-mix(in oklab, ${customHex} 11%, #ffffff);`,
    `  --accent-foreground: color-mix(in oklab, ${customHex} 78%, #111827);`,
    `  --dkf-accent: ${customHex};`,
    `  --dkf-on-accent: ${onAccent};`,
    `  --dkf-accent-hover: color-mix(in oklab, ${customHex} 82%, #ffffff);`,
    `  --dkf-accent-pressed: color-mix(in oklab, ${customHex} 95%, #000000);`,
    `  --dkf-accent-text: ${customHex};`,
    `  --dkf-accent-soft: rgb(${r} ${g} ${b} / 0.10);`,
    `  --dkf-accent-soft-hover: rgb(${r} ${g} ${b} / 0.16);`,
    `  --dkf-accent-ring: rgb(${r} ${g} ${b} / 0.32);`,
    `  --dkf-shadow-accent: 0 4px 12px -2px rgb(${r} ${g} ${b} / 0.32);`,
    `  --dkf-shadow-accent-hover: 0 8px 20px -3px rgb(${r} ${g} ${b} / 0.40);`,
    `}`,
    `:root.dark[data-accent="custom"] {`,
    `  --primary: ${customHex};`,
    `  --primary-foreground: ${onAccent};`,
    `  --ring: ${customHex};`,
    `  --accent: color-mix(in oklab, ${customHex} 18%, #141416);`,
    `  --accent-foreground: color-mix(in oklab, ${customHex} 72%, #ffffff);`,
    `  --dkf-accent: ${customHex};`,
    `  --dkf-on-accent: ${onAccent};`,
    `  --dkf-accent-hover: color-mix(in oklab, ${customHex} 86%, #ffffff);`,
    `  --dkf-accent-pressed: color-mix(in oklab, ${customHex} 94%, #000000);`,
    `  --dkf-accent-text: color-mix(in oklab, ${customHex} 82%, #ffffff);`,
    `  --dkf-accent-soft: rgb(${r} ${g} ${b} / 0.16);`,
    `  --dkf-accent-soft-hover: rgb(${r} ${g} ${b} / 0.24);`,
    `  --dkf-accent-ring: rgb(${r} ${g} ${b} / 0.38);`,
    `  --dkf-shadow-accent: 0 4px 14px -2px rgb(${r} ${g} ${b} / 0.36);`,
    `  --dkf-shadow-accent-hover: 0 8px 22px -3px rgb(${r} ${g} ${b} / 0.46);`,
    `}`,
  ].join('\n')

  const styleEl = existing ?? doc.createElement('style')
  if (!existing) {
    styleEl.setAttribute(CUSTOM_ACCENT_STYLE_ATTR, 'true')
    doc.head?.appendChild(styleEl)
  }
  styleEl.setAttribute('data-kanri-custom-seed', customHex)
  if (styleEl.textContent !== cssText) {
    styleEl.textContent = cssText
  }
}

export function applyThemeToDocument(
  mode: ThemeMode,
  accent: AccentSelection,
  reducedMotion: boolean,
  customAccentHex?: string | null,
): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  const prefersDark =
    typeof window !== 'undefined' &&
    window.matchMedia?.('(prefers-color-scheme: dark)').matches
  const effectiveDark = mode === 'dark' || (mode === 'system' && prefersDark)

  root.classList.toggle('dark', effectiveDark)
  root.dataset.theme = effectiveDark ? 'dark' : 'light'
  root.style.colorScheme = effectiveDark ? 'dark' : 'light'

  const normalizedCustom = normalizeHexColor(customAccentHex)
  if (accent === 'custom' && normalizedCustom) {
    root.setAttribute('data-accent', 'custom')
    syncCustomAccentStyle(document, normalizedCustom)
  } else {
    syncCustomAccentStyle(document, null)
    if (accent === 'blue' || accent === 'custom') {
      root.removeAttribute('data-accent')
    } else {
      root.setAttribute('data-accent', accent)
    }
  }

  if (reducedMotion) {
    root.setAttribute('data-reduced-motion', 'true')
  } else {
    root.removeAttribute('data-reduced-motion')
  }
}

/**
 * Generates the synchronous Zero-FOUC `<head>` bootstrap script from the exact
 * `THEME_STORAGE_KEYS` and `LEGACY_THEME_STORAGE_KEYS` constants so first paint
 * and client hydration never disagree.
 */
export function buildZeroFoucInitScript(): string {
  const kTheme = JSON.stringify(THEME_STORAGE_KEYS.themeMode)
  const kLegacyTheme = JSON.stringify(LEGACY_THEME_STORAGE_KEYS.themeMode)
  const kAccent = JSON.stringify(THEME_STORAGE_KEYS.accentColor)
  const kLegacyAccent = JSON.stringify(LEGACY_THEME_STORAGE_KEYS.accentColor)
  const kAccentCustom = JSON.stringify(THEME_STORAGE_KEYS.accentCustom)
  const kReduced = JSON.stringify(THEME_STORAGE_KEYS.reducedMotion)
  const kLocale = JSON.stringify(THEME_STORAGE_KEYS.locale)
  const presets = JSON.stringify(VALID_ACCENT_PRESETS)
  const locales = JSON.stringify(VALID_LOCALES)

  return `(function(){try{var r=document.documentElement;var s=window.localStorage;var t=s.getItem(${kTheme});if(!t){var lt=s.getItem(${kLegacyTheme});if(lt==='light'||lt==='dark'||lt==='system'){t=lt;s.setItem(${kTheme},lt);}if(lt!==null){s.removeItem(${kLegacyTheme});}}var dark=t==='dark'||(t==='system'&&window.matchMedia&&window.matchMedia('(prefers-color-scheme: dark)').matches);if(dark){r.classList.add('dark');r.dataset.theme='dark';r.style.colorScheme='dark';}else{r.classList.remove('dark');r.dataset.theme='light';r.style.colorScheme='light';}var a=s.getItem(${kAccent});if(!a){var la=s.getItem(${kLegacyAccent});if(la){a=la;s.setItem(${kAccent},la);}if(la!==null){s.removeItem(${kLegacyAccent});}}var ch=s.getItem(${kAccentCustom});var validHex=typeof ch==='string'&&/^#?[0-9a-f]{6}$/i.test(ch.trim())?(ch.trim().charAt(0)==='#'?ch.trim().toLowerCase():'#'+ch.trim().toLowerCase()):null;if(a==='custom'&&validHex){r.dataset.accent='custom';var h=validHex.slice(1);var rr=parseInt(h.slice(0,2),16),gg=parseInt(h.slice(2,4),16),bb=parseInt(h.slice(4,6),16);var s2l=function(c){var u=c/255;return u<=0.04045?u/12.92:Math.pow((u+0.055)/1.055,2.4);};var lum=0.2126*s2l(rr)+0.7152*s2l(gg)+0.0722*s2l(bb);var on=lum>0.42?'#18181b':'#ffffff';if(document.head){var st=document.createElement('style');st.setAttribute(${JSON.stringify(CUSTOM_ACCENT_STYLE_ATTR)},'true');st.setAttribute('data-kanri-custom-seed',validHex);st.textContent=':root[data-accent="custom"]{--primary:'+validHex+';--primary-foreground:'+on+';--ring:'+validHex+';--dkf-accent:'+validHex+';--dkf-on-accent:'+on+';--dkf-accent-soft:rgb('+rr+' '+gg+' '+bb+' / 0.10);--dkf-accent-ring:rgb('+rr+' '+gg+' '+bb+' / 0.32);}:root.dark[data-accent="custom"]{--primary:'+validHex+';--primary-foreground:'+on+';--ring:'+validHex+';--dkf-accent:'+validHex+';--dkf-on-accent:'+on+';--dkf-accent-soft:rgb('+rr+' '+gg+' '+bb+' / 0.16);--dkf-accent-ring:rgb('+rr+' '+gg+' '+bb+' / 0.38);}';document.head.appendChild(st);}}else if(a&&a!=='blue'&&${presets}.indexOf(a)!==-1){r.dataset.accent=a;}var m=s.getItem(${kReduced});if(m==='1'){s.setItem(${kReduced},'true');m='true';}else if(m==='0'){s.setItem(${kReduced},'false');m='false';}if(m==='true'){r.dataset.reducedMotion='true';}var l=s.getItem(${kLocale});if(l&&${locales}.indexOf(l)!==-1){r.lang=l;}}catch(e){}})();`
}

export const ZERO_FOUC_INIT_SCRIPT = buildZeroFoucInitScript()
