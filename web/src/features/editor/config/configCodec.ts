import type { StructuredConfigFormat } from '../editorCapabilities'
import { parseEnvConfig, serializeEnvConfig } from './envAdapter'
import { parseIniConfig, serializeIniConfig } from './iniAdapter'
import { parseJsonConfig, serializeJsonConfig } from './jsonAdapter'
import { parseTomlConfig, serializeTomlConfig } from './tomlAdapter'
import { parseYamlConfig, serializeYamlConfig } from './yamlAdapter'

export type ConfigValueType =
  | 'string'
  | 'number'
  | 'boolean'
  | 'null'
  | 'object'
  | 'array'
  | 'protected'

export interface ConfigEntryNode {
  id: string
  key: string
  type: ConfigValueType
  value?: string | number | boolean | null
  children?: ConfigEntryNode[]
  comment?: string
  raw?: string
  isSecret?: boolean
  line?: number
  duplicate?: boolean
}

export interface ConfigParseResult {
  format: StructuredConfigFormat
  ok: boolean
  error: string | null
  errorLine?: number
  nodes: ConfigEntryNode[]
  warnings: string[]
  supportsComments: boolean
  supportsTypes: boolean
  supportsNesting: boolean
  rootKind?: 'object' | 'array'
}

const SENSITIVE_KEY_RE =
  /(?:^|[_.-])(secret|token|password|passwd|pwd|api[_-]?key|private[_-]?key|access[_-]?key|client[_-]?secret|auth[_-]?token|signing[_-]?key)(?:$|[_.-])/i

export function isSensitiveConfigKey(key: string): boolean {
  return SENSITIVE_KEY_RE.test(key)
}

export function flattenConfigEntries(
  nodes: ConfigEntryNode[],
  prefix = '',
): Array<{
  path: string
  key: string
  type: ConfigValueType
  value: string
  isSecret: boolean
}> {
  const out: Array<{
    path: string
    key: string
    type: ConfigValueType
    value: string
    isSecret: boolean
  }> = []

  for (const node of nodes) {
    const path = prefix ? `${prefix}.${node.key}` : node.key
    if ((node.type === 'object' || node.type === 'array') && node.children) {
      if (node.children.length === 0) {
        out.push({
          path,
          key: node.key,
          type: node.type,
          value: node.type === 'array' ? '[]' : '{}',
          isSecret: Boolean(node.isSecret),
        })
      } else {
        out.push(...flattenConfigEntries(node.children, path))
      }
    } else {
      out.push({
        path,
        key: node.key,
        type: node.type,
        value:
          node.type === 'protected'
            ? node.raw ?? ''
            : node.type === 'null'
              ? 'null'
              : String(node.value ?? ''),
        isSecret: Boolean(node.isSecret || isSensitiveConfigKey(node.key)),
      })
    }
  }
  return out
}

export function parseStructuredConfig(
  format: StructuredConfigFormat,
  text: string,
): ConfigParseResult {
  switch (format) {
    case 'json':
      return parseJsonConfig(text)
    case 'yaml':
      return parseYamlConfig(text)
    case 'env':
      return parseEnvConfig(text)
    case 'ini':
      return parseIniConfig(text)
    case 'toml':
      return parseTomlConfig(text)
  }
}

export function serializeStructuredConfig(
  format: StructuredConfigFormat,
  originalText: string,
  nodes: ConfigEntryNode[],
  rootKind: 'object' | 'array' = 'object',
): string {
  switch (format) {
    case 'json':
      return serializeJsonConfig(originalText, nodes, rootKind)
    case 'yaml':
      return serializeYamlConfig(originalText, nodes, rootKind)
    case 'env':
      return serializeEnvConfig(originalText, nodes)
    case 'ini':
      return serializeIniConfig(originalText, nodes)
    case 'toml':
      return serializeTomlConfig(originalText, nodes)
  }
}
