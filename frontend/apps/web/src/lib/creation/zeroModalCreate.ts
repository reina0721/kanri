import i18next from '@/i18n'
import { nodesAPI } from '@/lib/api'
import { KanriApiError } from '@/lib/api/client'

export type SuiteKind = 'doc' | 'sheet' | 'bitable' | 'form' | 'whiteboard' | 'mindnote'

export const ALL_SUITE_KINDS: readonly SuiteKind[] = [
  'doc',
  'sheet',
  'bitable',
  'form',
  'whiteboard',
  'mindnote',
] as const

interface SuiteSpec {
  ext: string
  mimeType: string
  buildContent: (baseTitle: string) => string
}

function formatYamlTitleScalar(title: string): string {
  const trimmed = title.trim()
  if (!trimmed) return '""'
  if (/[:#[\]{}&*!|>'"%@`,?\\\r\n]|^[-?](\s|$)/.test(trimmed)) {
    return JSON.stringify(trimmed)
  }
  return trimmed
}

export const SUITE_SPECS: Record<SuiteKind, SuiteSpec> = {
  doc: {
    ext: '.md',
    mimeType: 'text/markdown',
    buildContent: (baseTitle) => `---\ntitle: ${formatYamlTitleScalar(baseTitle)}\n---\n\n`,
  },
  sheet: {
    ext: '.ksheet',
    mimeType: 'application/vnd.kanri.sheet+json',
    buildContent: () =>
      JSON.stringify(
        { version: 1, sheets: [{ id: 'sheet-1', name: 'Sheet 1', cellData: {} }] },
        null,
        2,
      ),
  },
  bitable: {
    ext: '.kbase',
    mimeType: 'application/vnd.kanri.bitable+json',
    buildContent: () => JSON.stringify({ version: 1, tables: [] }, null, 2),
  },
  form: {
    ext: '.kform',
    mimeType: 'application/vnd.kanri.form+json',
    buildContent: (baseTitle) =>
      JSON.stringify({ version: 1, title: baseTitle, fields: [] }, null, 2),
  },
  whiteboard: {
    ext: '.kboard',
    mimeType: 'application/vnd.kanri.whiteboard+json',
    buildContent: () =>
      JSON.stringify({ type: 'excalidraw', version: 2, elements: [], appState: {} }, null, 2),
  },
  mindnote: {
    ext: '.kmind',
    mimeType: 'application/vnd.kanri.mindnote+json',
    buildContent: (baseTitle) =>
      JSON.stringify(
        { version: 1, root: { id: 'root', text: baseTitle, children: [] } },
        null,
        2,
      ),
  },
}

type SupportedLocale = 'zh-Hans' | 'zh-Hant' | 'en' | 'ja' | 'ko'

const LOCALIZED_UNTITLED_BASE: Record<SupportedLocale, Record<SuiteKind, string>> = {
  'zh-Hans': {
    doc: '未命名文档',
    sheet: '未命名表格',
    bitable: '未命名多维表',
    form: '未命名表单',
    whiteboard: '未命名白板',
    mindnote: '未命名思维笔记',
  },
  'zh-Hant': {
    doc: '未命名文件',
    sheet: '未命名試算表',
    bitable: '未命名多維表',
    form: '未命名表單',
    whiteboard: '未命名白板',
    mindnote: '未命名思維筆記',
  },
  en: {
    doc: 'Untitled Document',
    sheet: 'Untitled Spreadsheet',
    bitable: 'Untitled Bitable',
    form: 'Untitled Form',
    whiteboard: 'Untitled Whiteboard',
    mindnote: 'Untitled Mind Note',
  },
  ja: {
    doc: '無題のドキュメント',
    sheet: '無題のスプレッドシート',
    bitable: '無題のマルチテーブル',
    form: '無題のフォーム',
    whiteboard: '無題のホワイトボード',
    mindnote: '無題のマインドノート',
  },
  ko: {
    doc: '제목 없는 문서',
    sheet: '제목 없는 스프레드시트',
    bitable: '제목 없는 바이테이블',
    form: '제목 없는 양식',
    whiteboard: '제목 없는 화이트보드',
    mindnote: '제목 없는 마인드노트',
  },
}

function normalizeLocale(raw?: string): SupportedLocale {
  const value = (raw || i18next.resolvedLanguage || i18next.language || 'en')
    .trim()
    .toLowerCase()
  if (
    value.startsWith('zh-hant') ||
    value.startsWith('zh-tw') ||
    value.startsWith('zh-hk') ||
    value.startsWith('zh-mo')
  ) {
    return 'zh-Hant'
  }
  if (value.startsWith('zh')) return 'zh-Hans'
  if (value.startsWith('ja')) return 'ja'
  if (value.startsWith('ko')) return 'ko'
  return 'en'
}

function stripExtension(name: string, ext: string): string {
  return name.toLowerCase().endsWith(ext) ? name.slice(0, -ext.length) : name
}

export function getDefaultSuiteTitle(suiteKind: SuiteKind, locale?: string): string {
  const normalized = normalizeLocale(locale)
  return LOCALIZED_UNTITLED_BASE[normalized][suiteKind]
}

export function isSuiteEnabled(
  suite: SuiteKind,
  enabledSuites?: ReadonlyArray<string> | null,
): boolean {
  if (!enabledSuites || enabledSuites.length === 0) return true
  return enabledSuites.includes(suite)
}

export interface CreateSuiteNodeInstantParams {
  spaceId: string
  parentId?: string | null
  suiteKind: SuiteKind
  locale?: string
  title?: string
}

export interface CreateSuiteNodeInstantResult {
  spaceId: string
  nodeId: string
  name: string
}

const MAX_CONFLICT_RETRIES = 8

/**
 * Instantly creates a cloud-native suite file node in the target space without any blocking modal.
 * Matches `UnifiedCreateMenu` payload shapes (`POST /api/v1/spaces/:spaceId/files`) and
 * automatically disambiguates default filename collisions on HTTP 409.
 */
export async function createSuiteNodeInstant(
  params: CreateSuiteNodeInstantParams,
): Promise<CreateSuiteNodeInstantResult> {
  const spec = SUITE_SPECS[params.suiteKind]
  const rawTitle = params.title?.trim()
  const baseTitle = rawTitle
    ? stripExtension(rawTitle, spec.ext)
    : getDefaultSuiteTitle(params.suiteKind, params.locale)
  const parentId = params.parentId?.trim() || undefined

  for (let attempt = 1; attempt <= MAX_CONFLICT_RETRIES; attempt += 1) {
    const candidateBase = attempt === 1 ? baseTitle : `${baseTitle} ${attempt}`
    const candidateName = `${candidateBase}${spec.ext}`
    try {
      const created = await nodesAPI.createFile(params.spaceId, {
        ...(parentId ? { parentId } : {}),
        name: candidateName,
        content: spec.buildContent(candidateBase),
        mimeType: spec.mimeType,
      })
      return {
        spaceId: params.spaceId,
        nodeId: created.nodeId,
        name: created.name,
      }
    } catch (err) {
      const isConflict = err instanceof KanriApiError && err.status === 409
      if (!isConflict || rawTitle || attempt === MAX_CONFLICT_RETRIES) {
        if (!isConflict || rawTitle) {
          throw err
        }
      }
    }
  }

  // Final timestamped fallback when 1..8 are all occupied
  const fallbackBase = `${baseTitle} ${Date.now().toString(36).slice(-4)}`
  const created = await nodesAPI.createFile(params.spaceId, {
    ...(parentId ? { parentId } : {}),
    name: `${fallbackBase}${spec.ext}`,
    content: spec.buildContent(fallbackBase),
    mimeType: spec.mimeType,
  })
  return {
    spaceId: params.spaceId,
    nodeId: created.nodeId,
    name: created.name,
  }
}
