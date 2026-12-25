import {
  getFileExtension,
  isAudioFile,
  isCsvFile,
  isEbookFile,
  isEditableTextFile,
  isEmailFile,
  isEnvFile,
  isImageFile,
  isMarkdownFile,
  isPdfFile,
  isPresentationFile,
  isSpreadsheetFile,
  isVideoFile,
  isWordFile,
  isZipFile,
} from './capabilities'
import type { ContentWidth } from './contentWidth'

export type FileCategory =
  | 'markdown'
  | 'bitable'
  | 'code'
  | 'data_config'
  | 'spreadsheet'
  | 'pdf'
  | 'word'
  | 'presentation'
  | 'image'
  | 'audio'
  | 'video'
  | 'archive'
  | 'email'
  | 'ebook'
  | 'ignore_rules'
  | 'text'
  | 'binary'

export interface FileTaxonomyInfo {
  category: FileCategory
  /** Short technical badge (e.g. "TS", "JSON", "PDF", "CSV") */
  badge: string
  /** Optimal default stage width for this file category */
  defaultWidth: ContentWidth
  /** Tailwind color class for the icon */
  iconClass: string
  /** Tailwind classes for subtle category pill */
  pillClass: string
}

const DATA_CONFIG_EXTS = new Set([
  'json',
  'jsonl',
  'ndjson',
  'yaml',
  'yml',
  'toml',
  'xml',
  'ini',
  'conf',
  'cfg',
  'properties',
  'env',
])

const CODE_EXTS = new Set([
  'js',
  'jsx',
  'mjs',
  'cjs',
  'ts',
  'tsx',
  'go',
  'py',
  'rs',
  'java',
  'kt',
  'swift',
  'c',
  'cpp',
  'cc',
  'h',
  'hpp',
  'cs',
  'rb',
  'php',
  'vue',
  'svelte',
  'graphql',
  'gql',
  'proto',
  'tf',
  'sh',
  'bash',
  'zsh',
  'ps1',
  'bat',
  'cmd',
  'sql',
  'css',
  'scss',
  'less',
  'html',
  'htm',
  'diff',
  'patch',
  'dockerfile',
])

export function isIgnoreRulesFile(name: string): boolean {
  const lower = name.trim().toLowerCase()
  return (
    lower === '.gitignore' ||
    lower === '.kanriignore' ||
    lower === '.dockerignore' ||
    lower === '.npmignore' ||
    lower.endsWith('.gitignore') ||
    lower.endsWith('.kanriignore')
  )
}

export function classifyFileTaxonomy(
  name: string,
  mimeType?: string,
  previewKind?: string,
): FileTaxonomyInfo {
  const ext = getFileExtension(name)
  const extUpper = ext ? ext.toUpperCase() : ''

  if (isMarkdownFile(name, mimeType)) {
    return {
      category: 'markdown',
      badge: extUpper || 'MD',
      defaultWidth: 'reading',
      iconClass: 'text-primary',
      pillClass: 'bg-primary/10 text-primary border-primary/20',
    }
  }

  if (isIgnoreRulesFile(name)) {
    return {
      category: 'ignore_rules',
      badge: name.toLowerCase().includes('kanriignore') ? 'KANRIIGNORE' : 'IGNORE',
      defaultWidth: 'wide',
      iconClass: 'text-amber-600 dark:text-amber-400',
      pillClass: 'bg-amber-500/10 text-amber-700 dark:text-amber-300 border-amber-500/20',
    }
  }

  if (ext === 'kbase' || previewKind === 'bitable') {
    return {
      category: 'bitable',
      badge: 'BASE',
      defaultWidth: 'full',
      iconClass: 'text-indigo-600 dark:text-indigo-400',
      pillClass: 'bg-indigo-500/10 text-indigo-700 dark:text-indigo-300 border-indigo-500/20',
    }
  }

  if (ext === 'ksheet' || previewKind === 'sheet' || isCsvFile(name, mimeType) || isSpreadsheetFile(name, mimeType)) {
    return {
      category: 'spreadsheet',
      badge: ext === 'ksheet' ? 'SHEET' : extUpper || 'SHEET',
      defaultWidth: 'full',
      iconClass: 'text-emerald-600 dark:text-emerald-400',
      pillClass: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20',
    }
  }

  if (isPdfFile(name, mimeType, previewKind)) {
    return {
      category: 'pdf',
      badge: 'PDF',
      defaultWidth: 'wide',
      iconClass: 'text-rose-600 dark:text-rose-400',
      pillClass: 'bg-rose-500/10 text-rose-700 dark:text-rose-300 border-rose-500/20',
    }
  }

  if (isWordFile(name, mimeType)) {
    return {
      category: 'word',
      badge: extUpper || 'DOC',
      defaultWidth: 'wide',
      iconClass: 'text-blue-600 dark:text-blue-400',
      pillClass: 'bg-blue-500/10 text-blue-700 dark:text-blue-300 border-blue-500/20',
    }
  }

  if (isPresentationFile(name, mimeType)) {
    return {
      category: 'presentation',
      badge: extUpper || 'SLIDES',
      defaultWidth: 'wide',
      iconClass: 'text-orange-600 dark:text-orange-400',
      pillClass: 'bg-orange-500/10 text-orange-700 dark:text-orange-300 border-orange-500/20',
    }
  }

  if (isImageFile(name, mimeType, previewKind)) {
    return {
      category: 'image',
      badge: extUpper || 'IMG',
      defaultWidth: 'wide',
      iconClass: 'text-violet-600 dark:text-violet-400',
      pillClass: 'bg-violet-500/10 text-violet-700 dark:text-violet-300 border-violet-500/20',
    }
  }

  if (isAudioFile(name, mimeType, previewKind)) {
    return {
      category: 'audio',
      badge: extUpper || 'AUDIO',
      defaultWidth: 'reading',
      iconClass: 'text-pink-600 dark:text-pink-400',
      pillClass: 'bg-pink-500/10 text-pink-700 dark:text-pink-300 border-pink-500/20',
    }
  }

  if (isVideoFile(name, mimeType, previewKind)) {
    return {
      category: 'video',
      badge: extUpper || 'VIDEO',
      defaultWidth: 'wide',
      iconClass: 'text-fuchsia-600 dark:text-fuchsia-400',
      pillClass: 'bg-fuchsia-500/10 text-fuchsia-700 dark:text-fuchsia-300 border-fuchsia-500/20',
    }
  }

  if (isZipFile(mimeType, name)) {
    return {
      category: 'archive',
      badge: extUpper || 'ZIP',
      defaultWidth: 'full',
      iconClass: 'text-amber-600 dark:text-amber-400',
      pillClass: 'bg-amber-500/10 text-amber-700 dark:text-amber-300 border-amber-500/20',
    }
  }

  if (isEmailFile(name, mimeType, previewKind)) {
    return {
      category: 'email',
      badge: extUpper || 'MAIL',
      defaultWidth: 'reading',
      iconClass: 'text-sky-600 dark:text-sky-400',
      pillClass: 'bg-sky-500/10 text-sky-700 dark:text-sky-300 border-sky-500/20',
    }
  }

  if (isEbookFile(name, mimeType, previewKind)) {
    return {
      category: 'ebook',
      badge: 'EPUB',
      defaultWidth: 'wide',
      iconClass: 'text-teal-600 dark:text-teal-400',
      pillClass: 'bg-teal-500/10 text-teal-700 dark:text-teal-300 border-teal-500/20',
    }
  }

  if (
    DATA_CONFIG_EXTS.has(ext) ||
    isEnvFile(name) ||
    mimeType === 'application/json' ||
    mimeType === 'application/yaml' ||
    mimeType === 'application/x-yaml' ||
    mimeType === 'application/xml'
  ) {
    return {
      category: 'data_config',
      badge: isEnvFile(name) ? 'ENV' : extUpper || 'DATA',
      defaultWidth: 'wide',
      iconClass: 'text-cyan-600 dark:text-cyan-400',
      pillClass: 'bg-cyan-500/10 text-cyan-700 dark:text-cyan-300 border-cyan-500/20',
    }
  }

  if (CODE_EXTS.has(ext) || previewKind === 'code') {
    return {
      category: 'code',
      badge: extUpper || 'CODE',
      defaultWidth: 'wide',
      iconClass: 'text-indigo-600 dark:text-indigo-400',
      pillClass: 'bg-indigo-500/10 text-indigo-700 dark:text-indigo-300 border-indigo-500/20',
    }
  }

  if (isEditableTextFile(name, mimeType, previewKind)) {
    return {
      category: 'text',
      badge: extUpper || 'TXT',
      defaultWidth: ext === 'log' ? 'wide' : 'reading',
      iconClass: 'text-slate-600 dark:text-slate-300',
      pillClass: 'bg-muted text-muted-foreground border-border',
    }
  }

  return {
    category: 'binary',
    badge: extUpper || 'FILE',
    defaultWidth: 'reading',
    iconClass: 'text-muted-foreground',
    pillClass: 'bg-muted text-muted-foreground border-border',
  }
}
