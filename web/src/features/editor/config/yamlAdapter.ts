import {
  isAlias,
  isMap,
  isPair,
  isScalar,
  isSeq,
  parseDocument,
  YAMLMap,
  YAMLSeq,
  type Document,
} from 'yaml'
import {
  isSensitiveConfigKey,
  type ConfigEntryNode,
  type ConfigParseResult,
} from './configCodec'

function yamlNodeToEntry(
  key: string,
  valNode: unknown,
  idPrefix: string,
  comment?: string | null,
): ConfigEntryNode {
  const cleanComment = comment ? comment.trim() : undefined
  if (isAlias(valNode)) {
    return {
      id: idPrefix,
      key,
      type: 'protected',
      raw: `*${valNode.source}`,
      comment: cleanComment,
    }
  }
  if (isMap(valNode)) {
    const children: ConfigEntryNode[] = []
    valNode.items.forEach((pair, idx) => {
      if (!isPair(pair)) return
      if (!isScalar(pair.key)) {
        children.push({
          id: `${idPrefix}.${idx}`,
          key: String(pair.key ?? `#${idx}`),
          type: 'protected',
          raw: String(pair),
        })
        return
      }
      const k = String(pair.key.value ?? '')
      const cmt = pair.key.commentBefore || (isScalar(pair.value) ? pair.value.comment : undefined)
      children.push(yamlNodeToEntry(k, pair.value, `${idPrefix}.${idx}_${k}`, cmt))
    })
    return {
      id: idPrefix,
      key,
      type: 'object',
      children,
      comment: cleanComment,
    }
  }
  if (isSeq(valNode)) {
    const children = valNode.items.map((item, idx) =>
      yamlNodeToEntry(String(idx), item, `${idPrefix}.${idx}`),
    )
    return {
      id: idPrefix,
      key,
      type: 'array',
      children,
      comment: cleanComment,
    }
  }
  if (isScalar(valNode)) {
    const v = valNode.value
    const scalarComment = cleanComment || (valNode.comment ? valNode.comment.trim() : undefined)
    if (v === null || v === undefined) {
      return {
        id: idPrefix,
        key,
        type: 'null',
        value: null,
        comment: scalarComment,
        isSecret: isSensitiveConfigKey(key),
      }
    }
    if (typeof v === 'boolean') {
      return { id: idPrefix, key, type: 'boolean', value: v, comment: scalarComment }
    }
    if (typeof v === 'number') {
      return { id: idPrefix, key, type: 'number', value: v, comment: scalarComment }
    }
    return {
      id: idPrefix,
      key,
      type: 'string',
      value: String(v),
      comment: scalarComment,
      isSecret: isSensitiveConfigKey(key),
    }
  }
  return {
    id: idPrefix,
    key,
    type: 'null',
    value: null,
    comment: cleanComment,
  }
}

export function parseYamlConfig(text: string): ConfigParseResult {
  if (!text.trim()) {
    return {
      format: 'yaml',
      ok: true,
      error: null,
      nodes: [],
      warnings: [],
      supportsComments: true,
      supportsTypes: true,
      supportsNesting: true,
      rootKind: 'object',
    }
  }

  const doc = parseDocument(text, { keepSourceTokens: true })
  if (doc.errors.length > 0) {
    const first = doc.errors[0]!
    return {
      format: 'yaml',
      ok: false,
      error: first.message,
      errorLine: first.linePos?.[0]?.line,
      nodes: [],
      warnings: [],
      supportsComments: true,
      supportsTypes: true,
      supportsNesting: true,
    }
  }

  if (isSeq(doc.contents)) {
    return {
      format: 'yaml',
      ok: true,
      error: null,
      nodes: doc.contents.items.map((item, idx) =>
        yamlNodeToEntry(String(idx), item, `root.${idx}`),
      ),
      warnings: [],
      supportsComments: true,
      supportsTypes: true,
      supportsNesting: true,
      rootKind: 'array',
    }
  }

  if (isMap(doc.contents)) {
    const nodes: ConfigEntryNode[] = []
    doc.contents.items.forEach((pair, idx) => {
      if (!isPair(pair)) return
      if (!isScalar(pair.key)) {
        nodes.push({
          id: `root.${idx}`,
          key: String(pair.key ?? `#${idx}`),
          type: 'protected',
          raw: String(pair),
        })
        return
      }
      const k = String(pair.key.value ?? '')
      const cmt = pair.key.commentBefore || (isScalar(pair.value) ? pair.value.comment : undefined)
      nodes.push(yamlNodeToEntry(k, pair.value, `root.${idx}_${k}`, cmt))
    })
    return {
      format: 'yaml',
      ok: true,
      error: null,
      nodes,
      warnings: [],
      supportsComments: true,
      supportsTypes: true,
      supportsNesting: true,
      rootKind: 'object',
    }
  }

  return {
    format: 'yaml',
    ok: true,
    error: null,
    nodes: [],
    warnings: [],
    supportsComments: true,
    supportsTypes: true,
    supportsNesting: true,
    rootKind: 'object',
  }
}

function buildYamlValue(doc: Document, entry: ConfigEntryNode, existing?: unknown): unknown {
  if (entry.type === 'protected') {
    return existing ?? entry.raw ?? null
  }
  if (entry.type === 'object') {
    const map = isMap(existing) ? existing : new YAMLMap()
    syncYamlMap(doc, map, entry.children ?? [])
    return map
  }
  if (entry.type === 'array') {
    const seq = isSeq(existing) ? existing : new YAMLSeq()
    const nextItems = (entry.children ?? []).map((child, idx) =>
      buildYamlValue(doc, child, seq.items[idx]),
    )
    seq.items = nextItems
    return seq
  }
  const primitive =
    entry.type === 'null'
      ? null
      : entry.type === 'boolean'
        ? Boolean(entry.value)
        : entry.type === 'number'
          ? Number.isFinite(Number(entry.value))
            ? Number(entry.value)
            : 0
          : String(entry.value ?? '')

  if (isScalar(existing)) {
    existing.value = primitive
    if (entry.comment !== undefined) {
      existing.comment = entry.comment ? ` ${entry.comment}` : undefined
    }
    return existing
  }
  const node = doc.createNode(primitive)
  if (entry.comment && isScalar(node)) {
    node.comment = ` ${entry.comment}`
  }
  return node
}

function syncYamlMap(doc: Document, map: YAMLMap, entries: ConfigEntryNode[]): void {
  const existingByKey = new Map<string, (typeof map.items)[number]>()
  for (const pair of map.items) {
    if (isPair(pair) && isScalar(pair.key)) {
      existingByKey.set(String(pair.key.value ?? ''), pair)
    }
  }

  const nextPairs: typeof map.items = []
  for (const entry of entries) {
    const existingPair = existingByKey.get(entry.key)
    if (existingPair && isPair(existingPair)) {
      existingPair.value = buildYamlValue(doc, entry, existingPair.value)
      if (entry.comment !== undefined && isScalar(existingPair.value)) {
        existingPair.value.comment = entry.comment ? ` ${entry.comment}` : undefined
      }
      nextPairs.push(existingPair)
    } else {
      const val = buildYamlValue(doc, entry)
      const pair = doc.createPair(entry.key, val)
      nextPairs.push(pair)
    }
  }
  map.items = nextPairs
}

export function serializeYamlConfig(
  originalText: string,
  nodes: ConfigEntryNode[],
  rootKind: 'object' | 'array' = 'object',
): string {
  const eol = originalText.includes('\r\n') ? '\r\n' : '\n'
  const doc: Document = originalText.trim()
    ? parseDocument(originalText, { keepSourceTokens: true })
    : parseDocument(rootKind === 'array' ? '[]' : '{}', { keepSourceTokens: true })

  if (doc.errors.length > 0) {
    return originalText
  }

  if (rootKind === 'array') {
    const seq = isSeq(doc.contents) ? doc.contents : new YAMLSeq()
    seq.items = nodes.map((n, idx) => buildYamlValue(doc, n, seq.items[idx]))
    doc.contents = seq
  } else {
    const map = isMap(doc.contents) ? doc.contents : new YAMLMap()
    syncYamlMap(doc, map, nodes)
    doc.contents = map
  }

  const out = doc.toString({ lineWidth: 0 })
  return eol === '\r\n' ? out.replace(/\r?\n/g, '\r\n') : out
}
