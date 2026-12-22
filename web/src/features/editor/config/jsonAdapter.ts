import {
  isSensitiveConfigKey,
  type ConfigEntryNode,
  type ConfigParseResult,
} from './configCodec'

function detectJsonIndent(text: string): string | number {
  const lines = text.split(/\r?\n/)
  for (const line of lines) {
    const m = /^([ \t]+)"/.exec(line)
    if (m && m[1]) {
      if (m[1].startsWith('\t')) return '\t'
      return Math.min(8, m[1].length)
    }
  }
  return 2
}

function jsonValueToNode(key: string, val: unknown, idPrefix: string): ConfigEntryNode {
  if (val === null) {
    return { id: idPrefix, key, type: 'null', value: null, isSecret: isSensitiveConfigKey(key) }
  }
  if (Array.isArray(val)) {
    return {
      id: idPrefix,
      key,
      type: 'array',
      children: val.map((item, idx) => jsonValueToNode(String(idx), item, `${idPrefix}.${idx}`)),
    }
  }
  if (typeof val === 'object') {
    const entries = Object.entries(val as Record<string, unknown>)
    return {
      id: idPrefix,
      key,
      type: 'object',
      children: entries.map(([k, v], idx) => jsonValueToNode(k, v, `${idPrefix}.${idx}_${k}`)),
    }
  }
  if (typeof val === 'boolean') {
    return { id: idPrefix, key, type: 'boolean', value: val }
  }
  if (typeof val === 'number') {
    return { id: idPrefix, key, type: 'number', value: val }
  }
  return {
    id: idPrefix,
    key,
    type: 'string',
    value: String(val),
    isSecret: isSensitiveConfigKey(key),
  }
}

function nodeToJsonValue(node: ConfigEntryNode): unknown {
  if (node.type === 'null') return null
  if (node.type === 'boolean') return Boolean(node.value)
  if (node.type === 'number') {
    const n = Number(node.value)
    return Number.isFinite(n) ? n : 0
  }
  if (node.type === 'array') {
    return (node.children ?? []).map(nodeToJsonValue)
  }
  if (node.type === 'object') {
    const obj: Record<string, unknown> = {}
    for (const child of node.children ?? []) {
      obj[child.key] = nodeToJsonValue(child)
    }
    return obj
  }
  if (node.type === 'protected') {
    try {
      return JSON.parse(node.raw ?? 'null')
    } catch {
      return node.raw ?? ''
    }
  }
  return String(node.value ?? '')
}

export function parseJsonConfig(text: string): ConfigParseResult {
  if (!text.trim()) {
    return {
      format: 'json',
      ok: true,
      error: null,
      nodes: [],
      warnings: [],
      supportsComments: false,
      supportsTypes: true,
      supportsNesting: true,
      rootKind: 'object',
    }
  }

  try {
    const parsed: unknown = JSON.parse(text)
    if (Array.isArray(parsed)) {
      return {
        format: 'json',
        ok: true,
        error: null,
        nodes: parsed.map((item, idx) => jsonValueToNode(String(idx), item, `root.${idx}`)),
        warnings: [],
        supportsComments: false,
        supportsTypes: true,
        supportsNesting: true,
        rootKind: 'array',
      }
    }
    if (parsed !== null && typeof parsed === 'object') {
      const entries = Object.entries(parsed as Record<string, unknown>)
      return {
        format: 'json',
        ok: true,
        error: null,
        nodes: entries.map(([k, v], idx) => jsonValueToNode(k, v, `root.${idx}_${k}`)),
        warnings: [],
        supportsComments: false,
        supportsTypes: true,
        supportsNesting: true,
        rootKind: 'object',
      }
    }
    return {
      format: 'json',
      ok: false,
      error: 'Root JSON value must be an object or array for visual tree editing.',
      nodes: [],
      warnings: [],
      supportsComments: false,
      supportsTypes: true,
      supportsNesting: true,
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    return {
      format: 'json',
      ok: false,
      error: msg,
      nodes: [],
      warnings: [],
      supportsComments: false,
      supportsTypes: true,
      supportsNesting: true,
    }
  }
}

export function serializeJsonConfig(
  originalText: string,
  nodes: ConfigEntryNode[],
  rootKind: 'object' | 'array' = 'object',
): string {
  const indent = detectJsonIndent(originalText)
  const eol = originalText.includes('\r\n') ? '\r\n' : '\n'
  const trailingNewline = originalText.endsWith('\n') || !originalText.trim()

  const value =
    rootKind === 'array'
      ? nodes.map(nodeToJsonValue)
      : nodes.reduce<Record<string, unknown>>((acc, n) => {
          acc[n.key] = nodeToJsonValue(n)
          return acc
        }, {})

  const json = JSON.stringify(value, null, indent).replace(/\n/g, eol)
  return trailingNewline ? json + eol : json
}
