import { format, formatDistanceToNow } from 'date-fns'
import { enUS, ja, ko, zhCN, zhTW, type Locale } from 'date-fns/locale'

const DATE_FNS_LOCALES: Record<string, Locale> = {
  'zh-Hans': zhCN,
  'zh-Hant': zhTW,
  en: enUS,
  ja,
  ko,
}

function resolveDateLocale(lang?: string): Locale {
  if (!lang) return zhCN
  if (DATE_FNS_LOCALES[lang]) return DATE_FNS_LOCALES[lang]
  const base = lang.split('-')[0]
  if (base === 'zh') return lang.toLowerCase().includes('tw') || lang.toLowerCase().includes('hk') ? zhTW : zhCN
  return DATE_FNS_LOCALES[base] ?? enUS
}

export function formatTimestamp(value?: string | number | null, lang?: string): string {
  if (value === undefined || value === null || value === '' || value === 0) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return String(value)
  return format(d, 'yyyy-MM-dd HH:mm', { locale: resolveDateLocale(lang) })
}

export function formatRelativeTime(iso?: string | null, lang?: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return formatDistanceToNow(d, { addSuffix: true, locale: resolveDateLocale(lang) })
}
