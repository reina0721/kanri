import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const LOCALES = ['en', 'zh-Hans', 'zh-Hant', 'ja', 'ko'] as const
const NAMESPACES = ['common', 'editor', 'viewer', 'kanri'] as const

const LOCALES_ROOT = path.resolve(__dirname, '..')
const SRC_ROOT = path.resolve(__dirname, '../..')

function flattenObject(obj: Record<string, unknown>, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(obj)) {
    const fullKey = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      Object.assign(out, flattenObject(v as Record<string, unknown>, fullKey))
    } else {
      out[fullKey] = String(v ?? '')
    }
  }
  return out
}

function extractPlaceholders(str: string): string[] {
  const matches = str.match(/\{\{[^}]+\}\}/g) ?? []
  return Array.from(new Set(matches)).sort()
}

function walkTsFiles(dir: string): string[] {
  const results: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      if (entry.name === '__tests__' || entry.name === 'node_modules') continue
      results.push(...walkTsFiles(full))
    } else if ((entry.name.endsWith('.ts') || entry.name.endsWith('.tsx')) && !entry.name.endsWith('.test.ts') && !entry.name.endsWith('.test.tsx')) {
      results.push(full)
    }
  }
  return results
}

function loadNamespace(locale: string, ns: string): Record<string, string> {
  if (ns === 'kanri') {
    const domainsDir = path.join(LOCALES_ROOT, locale, 'domains')
    const merged: Record<string, string> = {}
    for (const file of fs.readdirSync(domainsDir).filter((f) => f.endsWith('.json')).sort()) {
      const json = JSON.parse(fs.readFileSync(path.join(domainsDir, file), 'utf8')) as Record<string, unknown>
      Object.assign(merged, flattenObject(json))
    }
    return merged
  }
  const filePath = path.join(LOCALES_ROOT, locale, `${ns}.json`)
  const json = JSON.parse(fs.readFileSync(filePath, 'utf8')) as Record<string, unknown>
  return flattenObject(json)
}

describe('5-Locale i18n parity & UI hygiene guards', () => {
  for (const ns of NAMESPACES) {
    const loaded: Record<string, Record<string, string>> = {}
    for (const locale of LOCALES) {
      loaded[locale] = loadNamespace(locale, ns)
    }

    const baseKeys = Object.keys(loaded.en).sort()

    it(`keeps 100% identical key sets across all 5 locales for namespace "${ns}"`, () => {
      for (const locale of LOCALES) {
        expect(Object.keys(loaded[locale]).sort(), `${locale}/${ns}.json key mismatch`).toEqual(
          baseKeys,
        )
      }
    })

    it(`preserves identical {{placeholder}} sets across all 5 locales for namespace "${ns}"`, () => {
      for (const key of baseKeys) {
        const expectedPlaceholders = extractPlaceholders(loaded.en[key])
        for (const locale of LOCALES) {
          expect(
            extractPlaceholders(loaded[locale][key]),
            `${locale}/${ns}.json placeholder mismatch at "${key}"`,
          ).toEqual(expectedPlaceholders)
        }
      }
    })

    it(`contains zero brand/jargon leaks across all 5 locales for namespace "${ns}"`, () => {
      const forbidden = [/leafwiki/i, /\bAccountID\b/, /\bSHA-256\b/i, /\bACL-filtered\b/i]
      for (const locale of LOCALES) {
        for (const [key, value] of Object.entries(loaded[locale])) {
          for (const pattern of forbidden) {
            expect(
              pattern.test(value),
              `Forbidden text ${pattern} found in ${locale}/${ns}.json -> ${key}: "${value}"`,
            ).toBe(false)
          }
        }
      }
    })

    it(`contains no untranslated multi-word English fallbacks in zh-Hant, ja, ko for namespace "${ns}"`, () => {
      const nonEnglish = ['zh-Hant', 'ja', 'ko'] as const
      const allowedShared = new Set([
        'Kanri',
        'Markdown',
        'PDF',
        'CSV',
        'JSON',
        'YAML',
        'URL',
        'TOTP',
        'OTP',
        'IP',
        'CIDR',
        '100%',
        'v{{version}}',
        '{{size}}',
        '{{used}} / {{total}}',
        '{{count}}',
      ])

      for (const locale of nonEnglish) {
        for (const key of baseKeys) {
          const enVal = loaded.en[key].trim()
          const locVal = loaded[locale][key].trim()
          if (allowedShared.has(enVal)) continue
          // Only flag strings that look like multi-word English phrases left identically copied
          const isMultiWordEnglish = /[A-Za-z]{3,}\s+[A-Za-z]{3,}/.test(enVal)
          if (isMultiWordEnglish) {
            expect(
              locVal,
              `Untranslated English string in ${locale}/${ns}.json at "${key}"`,
            ).not.toBe(enVal)
          }
        }
      }
    })
  }

  it('uses zero native window.confirm() or window.prompt() calls anywhere in web/src', () => {
    const files = walkTsFiles(SRC_ROOT)
    const offenders: string[] = []
    for (const file of files) {
      const content = fs.readFileSync(file, 'utf8')
      if (/\bwindow\.(confirm|prompt)\s*\(/.test(content)) {
        offenders.push(path.relative(SRC_ROOT, file))
      }
    }
    expect(offenders).toEqual([])
  })

  it('decouples multi-modal collaboration copy from legacy text-only collab assumptions and preserves binary checkout lock contracts across all 5 locales', () => {
    const legacyTextOnlyPatterns = [
      /Visual mode pauses during real-time collaboration/i,
      /实时协同房间运行在文本协同模式/,
      /即時協作房間以純文字模式執行/,
      /リアルタイム共同編集ではテキストモードで動作/,
      /실시간 협업 중에는 텍스트 모드로 동작/,
    ]

    const requiredCheckoutLockKeys = [
      'errors.nodeLocked',
      'locks.checkoutBtn',
      'locks.kindExclusive',
      'locks.kindAdvisory',
      'locks.forceUnlockBtn',
      'locks.editBlockedByExclusiveLock',
      'viewer.officeEditExclusiveLockBadge',
      'viewer.officeEditAdvisoryLockBadge',
      'viewer.officeEditFallbackLocked',
      'notifications.kinds.lock.force_unlocked',
    ]

    const requiredMultiModalCollabKanriKeys = [
      'collab.startLiveBtn',
      'collab.leaveLiveBtn',
      'collab.statusConnected',
      'collab.statusSyncing',
      'collab.statusReconnecting',
      'collab.statusOffline',
      'collab.statusReadOnly',
      'collab.statusRevoked',
      'collab.readOnlyDowngradeNotice',
      'collab.externalVersionNotice',
      'collab.followingPeer',
      'collab.followPeerHint',
      'collab.stopFollowingPeer',
      'collab.archiveVersionBtn',
      'collab.archivedToast',
      'collab.modes.page',
      'collab.modes.code',
      'collab.modes.canvas',
      'collab.modes.sheet',
      'errors.collabLockConflict',
      'errors.collabRetentionBlocked',
      'errors.collabDisabled',
      'errors.collabRoomFull',
      'errors.collabInvalidTicket',
      'errors.collabApprovalRequired',
      'errors.collabVersionConflict',
      'errors.collabUnavailable',
    ]

    const requiredMultiModalCollabEditorKeys = [
      'sessionBar.statusLiveCollab',
      'sessionBar.collabVisualDisabledHint',
      'sessionBar.collabModeSwitchHint',
      'collabGuard.title',
      'collabGuard.description',
      'collabGuard.saveAndJoin',
      'collabGuard.discardAndJoin',
    ]

    for (const locale of LOCALES) {
      const editorFlat = loadNamespace(locale, 'editor')
      const kanriFlat = loadNamespace(locale, 'kanri')

      const hint = editorFlat['sessionBar.collabVisualDisabledHint'] ?? ''
      for (const pattern of legacyTextOnlyPatterns) {
        expect(
          pattern.test(hint),
          `Legacy text-only collab assumption leaked in ${locale}/editor.json -> sessionBar.collabVisualDisabledHint: "${hint}"`,
        ).toBe(false)
      }

      for (const key of requiredMultiModalCollabEditorKeys) {
        expect(editorFlat[key]?.trim(), `${locale}/editor.json missing "${key}"`).toBeTruthy()
      }
      for (const key of requiredCheckoutLockKeys) {
        expect(kanriFlat[key]?.trim(), `${locale}/kanri.json missing "${key}"`).toBeTruthy()
      }
      for (const key of requiredMultiModalCollabKanriKeys) {
        expect(kanriFlat[key]?.trim(), `${locale}/kanri.json missing "${key}"`).toBeTruthy()
      }
    }
  })
})
