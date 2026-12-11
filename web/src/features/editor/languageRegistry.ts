import { css } from '@codemirror/lang-css'
import { go } from '@codemirror/lang-go'
import { html } from '@codemirror/lang-html'
import { java } from '@codemirror/lang-java'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { markdown } from '@codemirror/lang-markdown'
import { python } from '@codemirror/lang-python'
import { rust } from '@codemirror/lang-rust'
import { sql } from '@codemirror/lang-sql'
import { xml } from '@codemirror/lang-xml'
import { yaml } from '@codemirror/lang-yaml'
import { StreamLanguage } from '@codemirror/language'
import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import type { Extension } from '@codemirror/state'

export type EditorLanguageId =
  | 'markdown'
  | 'javascript'
  | 'jsx'
  | 'typescript'
  | 'tsx'
  | 'go'
  | 'python'
  | 'sql'
  | 'html'
  | 'css'
  | 'xml'
  | 'rust'
  | 'java'
  | 'json'
  | 'yaml'
  | 'shell'
  | 'dockerfile'
  | 'toml'
  | 'plaintext'

const EXT_TO_LANGUAGE: Record<string, EditorLanguageId> = {
  md: 'markdown',
  markdown: 'markdown',
  mdx: 'markdown',
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'jsx',
  ts: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  tsx: 'tsx',
  go: 'go',
  py: 'python',
  pyw: 'python',
  sql: 'sql',
  html: 'html',
  htm: 'html',
  css: 'css',
  scss: 'css',
  less: 'css',
  xml: 'xml',
  svg: 'xml',
  xhtml: 'xml',
  rs: 'rust',
  java: 'java',
  json: 'json',
  jsonc: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  sh: 'shell',
  bash: 'shell',
  zsh: 'shell',
  dockerfile: 'dockerfile',
  toml: 'toml',
}

const DIRECT_LANGUAGE_ALIASES: Record<string, EditorLanguageId> = {
  markdown: 'markdown',
  md: 'markdown',
  javascript: 'javascript',
  js: 'javascript',
  jsx: 'jsx',
  typescript: 'typescript',
  ts: 'typescript',
  tsx: 'tsx',
  go: 'go',
  golang: 'go',
  python: 'python',
  py: 'python',
  sql: 'sql',
  html: 'html',
  css: 'css',
  scss: 'css',
  xml: 'xml',
  rust: 'rust',
  rs: 'rust',
  java: 'java',
  json: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  shell: 'shell',
  bash: 'shell',
  sh: 'shell',
  zsh: 'shell',
  dockerfile: 'dockerfile',
  toml: 'toml',
  plaintext: 'plaintext',
  text: 'plaintext',
}

const MIME_TO_LANGUAGE: Record<string, EditorLanguageId> = {
  'text/markdown': 'markdown',
  'text/x-markdown': 'markdown',
  'application/json': 'json',
  'text/json': 'json',
  'application/yaml': 'yaml',
  'application/x-yaml': 'yaml',
  'text/yaml': 'yaml',
  'text/x-yaml': 'yaml',
  'application/javascript': 'javascript',
  'text/javascript': 'javascript',
  'application/typescript': 'typescript',
  'text/typescript': 'typescript',
  'text/x-go': 'go',
  'text/x-python': 'python',
  'application/sql': 'sql',
  'text/x-sql': 'sql',
  'text/html': 'html',
  'text/css': 'css',
  'application/xml': 'xml',
  'text/xml': 'xml',
  'image/svg+xml': 'xml',
  'text/x-rust': 'rust',
  'text/x-java-source': 'java',
  'text/x-shellscript': 'shell',
  'application/x-sh': 'shell',
  'application/toml': 'toml',
  'text/x-toml': 'toml',
}

export function resolveEditorLanguage(
  filenameOrLang?: string,
  mimeType?: string,
): EditorLanguageId {
  const raw = (filenameOrLang ?? '').trim()
  if (raw) {
    const lower = raw.toLowerCase()
    const baseName = lower.split(/[\\/]/).pop() ?? lower
    if (baseName === 'dockerfile' || baseName.startsWith('dockerfile.')) {
      return 'dockerfile'
    }
    if (DIRECT_LANGUAGE_ALIASES[lower]) {
      return DIRECT_LANGUAGE_ALIASES[lower]!
    }
    const dotIdx = baseName.lastIndexOf('.')
    if (dotIdx > 0 && dotIdx < baseName.length - 1) {
      const ext = baseName.slice(dotIdx + 1)
      if (EXT_TO_LANGUAGE[ext]) {
        return EXT_TO_LANGUAGE[ext]!
      }
    }
  }

  if (mimeType) {
    const cleanMime = mimeType.split(';')[0]?.trim().toLowerCase() ?? ''
    if (MIME_TO_LANGUAGE[cleanMime]) {
      return MIME_TO_LANGUAGE[cleanMime]!
    }
  }

  return 'plaintext'
}

export function getLanguageExtension(
  filenameOrLang?: string,
  mimeType?: string,
): Extension {
  const lang = resolveEditorLanguage(filenameOrLang, mimeType)
  switch (lang) {
    case 'markdown':
      return markdown()
    case 'javascript':
      return javascript()
    case 'jsx':
      return javascript({ jsx: true })
    case 'typescript':
      return javascript({ typescript: true })
    case 'tsx':
      return javascript({ jsx: true, typescript: true })
    case 'go':
      return go()
    case 'python':
      return python()
    case 'sql':
      return sql()
    case 'html':
      return html()
    case 'css':
      return css()
    case 'xml':
      return xml()
    case 'rust':
      return rust()
    case 'java':
      return java()
    case 'json':
      return json()
    case 'yaml':
      return yaml()
    case 'shell':
      return StreamLanguage.define(shell)
    case 'dockerfile':
      return StreamLanguage.define(dockerFile)
    case 'toml':
      return StreamLanguage.define(toml)
    case 'plaintext':
    default:
      return []
  }
}
