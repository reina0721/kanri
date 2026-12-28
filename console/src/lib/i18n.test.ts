import { describe, expect, it } from 'vitest'
import { CONSOLE_LOCALES, changeConsoleLocale, loadConsoleLocale } from './i18n'

function catalogShape(object: Record<string, unknown>, prefix = ''): Record<string, string[]> {
  const keys: Record<string, string[]> = {}
  for (const [key, value] of Object.entries(object)) {
    const path = prefix ? `${prefix}.${key}` : key
    if (typeof value === 'string' && value.trim()) {
      keys[path] = [...new Set(value.match(/{{[^}]+}}/g) ?? [])].sort()
    } else if (value && typeof value === 'object' && !Array.isArray(value)) {
      Object.assign(keys, catalogShape(value as Record<string, unknown>, path))
    } else {
      throw new Error(`Expected a non-empty translation at ${path}`)
    }
  }
  return keys
}

describe('console translation catalogs', () => {
  it.each(CONSOLE_LOCALES)('preserves keys and placeholders in $code', async ({ code }) => {
    const en = catalogShape(await loadConsoleLocale('en'))
    const target = catalogShape(await loadConsoleLocale(code))
    expect(target).toEqual(en)
  })

  it.each(CONSOLE_LOCALES)('syncs documentElement.lang to $code on locale change', async ({ code }) => {
    await changeConsoleLocale(code)
    expect(document.documentElement.lang).toBe(code)
  })
})
