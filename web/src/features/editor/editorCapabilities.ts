import { getFileExtension, isCsvFile, isEnvFile, isMarkdownFile } from '@/lib/capabilities'
import type { ContentWidth } from '@/lib/contentWidth'
import { isIgnoreRulesFile } from '@/lib/fileTaxonomy'
import type { EditorMode } from '@/stores/userSettings'

export type VisualEditorFamily =
  | 'markdown'
  | 'tabular'
  | 'structured_config'
  | 'ignore_rules'
  | 'none'

export type StructuredConfigFormat = 'json' | 'yaml' | 'toml' | 'env' | 'ini'

const INI_EXTS = new Set(['ini', 'conf', 'cfg', 'properties'])

export function resolveStructuredConfigFormat(
  name: string,
  mimeType?: string,
): StructuredConfigFormat | null {
  if (isEnvFile(name)) return 'env'
  const ext = getFileExtension(name)
  if (ext === 'json' || mimeType === 'application/json') return 'json'
  if (
    ext === 'yaml' ||
    ext === 'yml' ||
    mimeType === 'application/yaml' ||
    mimeType === 'application/x-yaml'
  ) {
    return 'yaml'
  }
  if (ext === 'toml' || mimeType === 'application/toml') return 'toml'
  if (INI_EXTS.has(ext)) return 'ini'
  return null
}

export function resolveVisualEditorFamily(
  name: string,
  mimeType?: string,
): VisualEditorFamily {
  if (isMarkdownFile(name, mimeType)) return 'markdown'
  if (isIgnoreRulesFile(name)) return 'ignore_rules'
  if (isCsvFile(name, mimeType)) return 'tabular'
  if (resolveStructuredConfigFormat(name, mimeType) !== null) return 'structured_config'
  return 'none'
}

export function supportsVisualEditing(name: string, mimeType?: string): boolean {
  return resolveVisualEditorFamily(name, mimeType) !== 'none'
}

export function supportsSplitPreview(name: string, mimeType?: string): boolean {
  return resolveVisualEditorFamily(name, mimeType) !== 'none'
}

export function resolveAvailableEditModes(
  name: string,
  mimeType?: string,
): readonly EditorMode[] {
  if (supportsVisualEditing(name, mimeType)) {
    return ['wysiwyg', 'split', 'markdown'] as const
  }
  return ['markdown'] as const
}

export function resolveDefaultEditView(
  name: string,
  mimeType: string | undefined,
  preferredMode: EditorMode,
): EditorMode {
  const family = resolveVisualEditorFamily(name, mimeType)
  if (family === 'none') {
    return 'markdown'
  }
  return preferredMode
}

export function resolveDefaultVisualWidth(family: VisualEditorFamily): ContentWidth {
  switch (family) {
    case 'tabular':
      return 'full'
    case 'structured_config':
    case 'ignore_rules':
      return 'wide'
    case 'markdown':
    default:
      return 'reading'
  }
}
