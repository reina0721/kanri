import microdiff from 'microdiff'
import { diff3Merge, diff3MergeRegions } from 'node-diff3'
import { parse as parseYaml, stringify as stringifyYaml } from 'yaml'

export interface MergeConflictItem {
  id: string
  label: string
  base?: string
  local: string
  remote: string
}

export interface Merge3WayResult<T> {
  merged: T
  hasConflicts: boolean
  conflicts: MergeConflictItem[]
  autoMergedCount: number
}

// ============================================================================
// Shared Helpers
// ============================================================================

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

function deepClone<T>(val: T): T {
  if (val === null || typeof val !== 'object') return val
  if (typeof structuredClone === 'function') {
    return structuredClone(val)
  }
  return JSON.parse(JSON.stringify(val)) as T
}

function deepEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true
  if (a === null || b === null || typeof a !== 'object' || typeof b !== 'object') {
    return false
  }
  if (Array.isArray(a) !== Array.isArray(b)) return false
  return microdiff(a as Record<string, unknown>, b as Record<string, unknown>).length === 0
}

function arraysEqual(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false
  }
  return true
}

function stringifyBrief(val: unknown): string {
  if (val === undefined) return ''
  if (typeof val === 'string') return val
  try {
    return JSON.stringify(val)
  } catch {
    return String(val)
  }
}

/**
 * 3-way merge of an ordered list of unique IDs.
 * Preserves local ordering, appends remote-only insertions, and applies deletions
 * unless the other side modified/rescued the item (handled via `keepIds`).
 */
function mergeOrderedIdList(
  baseIds: string[],
  localIds: string[],
  remoteIds: string[],
  keepIds?: Set<string>,
): { ids: string[]; changed: boolean } {
  const baseSet = new Set(baseIds)
  const localSet = new Set(localIds)
  const remoteSet = new Set(remoteIds)

  const localRemoved = new Set<string>()
  for (const id of baseIds) {
    if (!localSet.has(id) && !keepIds?.has(id)) localRemoved.add(id)
  }
  const remoteRemoved = new Set<string>()
  for (const id of baseIds) {
    if (!remoteSet.has(id) && !keepIds?.has(id)) remoteRemoved.add(id)
  }

  const merged: string[] = []
  const seen = new Set<string>()

  // Start with local order, omitting items deleted by remote (unless rescued in keepIds)
  for (const id of localIds) {
    if (remoteRemoved.has(id)) continue
    if (!seen.has(id)) {
      seen.add(id)
      merged.push(id)
    }
  }

  // Insert remote additions (and any rescued items from remote)
  for (let i = 0; i < remoteIds.length; i += 1) {
    const id = remoteIds[i]
    if (id === undefined) continue
    if (seen.has(id)) continue
    if (localRemoved.has(id)) continue
    if (!baseSet.has(id) || keepIds?.has(id)) {
      // Try to insert after its predecessor in remote if present in merged,
      // advancing past any local-only additions anchored at the same predecessor.
      let insertAt = merged.length
      if (i > 0) {
        const prevRemoteId = remoteIds[i - 1]
        const prevIdx = prevRemoteId !== undefined ? merged.indexOf(prevRemoteId) : -1
        if (prevIdx !== -1) {
          insertAt = prevIdx + 1
          while (insertAt < merged.length) {
            const existingAt = merged[insertAt]
            if (existingAt === undefined || baseSet.has(existingAt) || remoteSet.has(existingAt)) {
              break
            }
            insertAt += 1
          }
        }
      }
      merged.splice(insertAt, 0, id)
      seen.add(id)
    }
  }

  // Ensure any explicitly rescued items are included
  if (keepIds) {
    for (const id of keepIds) {
      if (!seen.has(id)) {
        seen.add(id)
        merged.push(id)
      }
    }
  }

  const changed = !arraysEqual(merged, localIds) || !arraysEqual(merged, baseIds)
  return { ids: merged, changed }
}

function mergePlainObject3Way(
  baseObj: Record<string, unknown>,
  localObj: Record<string, unknown>,
  remoteObj: Record<string, unknown>,
  prefix: string,
  conflicts: MergeConflictItem[],
): { merged: Record<string, unknown>; autoMergedCount: number } {
  const keys = new Set([
    ...Object.keys(baseObj),
    ...Object.keys(localObj),
    ...Object.keys(remoteObj),
  ])
  const merged: Record<string, unknown> = {}
  let autoMergedCount = 0

  for (const key of keys) {
    const hasB = key in baseObj
    const hasL = key in localObj
    const hasR = key in remoteObj
    const bVal = hasB ? baseObj[key] : undefined
    const lVal = hasL ? localObj[key] : undefined
    const rVal = hasR ? remoteObj[key] : undefined

    if (deepEqual(lVal, rVal)) {
      if (hasL) merged[key] = deepClone(lVal)
      if (!deepEqual(lVal, bVal)) autoMergedCount += 1
      continue
    }
    if (deepEqual(lVal, bVal)) {
      if (hasR) merged[key] = deepClone(rVal)
      autoMergedCount += 1
      continue
    }
    if (deepEqual(rVal, bVal)) {
      if (hasL) merged[key] = deepClone(lVal)
      autoMergedCount += 1
      continue
    }

    // Both changed to different values: recurse if both are plain objects
    if (isPlainObject(lVal) && isPlainObject(rVal)) {
      const sub = mergePlainObject3Way(
        isPlainObject(bVal) ? bVal : {},
        lVal,
        rVal,
        prefix ? `${prefix}.${key}` : key,
        conflicts,
      )
      merged[key] = sub.merged
      autoMergedCount += sub.autoMergedCount
      continue
    }

    // True collision: keep local in merged, emit conflict
    if (hasL) merged[key] = deepClone(lVal)
    const label = prefix ? `${prefix}.${key}` : key
    conflicts.push({
      id: label,
      label,
      base: stringifyBrief(bVal),
      local: stringifyBrief(lVal),
      remote: stringifyBrief(rVal),
    })
  }

  return { merged, autoMergedCount }
}

// ============================================================================
// 1. Markdown 3-Way Merger (Frontmatter YAML + Line Diff3 + Word Segmenter)
// ============================================================================

interface SplitFrontmatter {
  hasFrontmatter: boolean
  frontmatter: Record<string, unknown> | null
  rawFrontmatter: string
  body: string
}

function splitMarkdownFrontmatter(text: string): SplitFrontmatter {
  const normalized = text.replace(/\r\n/g, '\n')
  if (!normalized.startsWith('---\n') && normalized !== '---') {
    return { hasFrontmatter: false, frontmatter: null, rawFrontmatter: '', body: normalized }
  }
  const rest = normalized.slice(4)
  const closeIdx = rest.search(/^---[ \t]*(\n|$)/m)
  if (closeIdx === -1) {
    return { hasFrontmatter: false, frontmatter: null, rawFrontmatter: '', body: normalized }
  }
  const rawYaml = rest.slice(0, closeIdx)
  const afterClose = rest.slice(closeIdx)
  const newlineAfterClose = afterClose.indexOf('\n')
  const body = newlineAfterClose === -1 ? '' : afterClose.slice(newlineAfterClose + 1)

  try {
    const parsed: unknown = parseYaml(rawYaml)
    if (parsed === null || parsed === undefined) {
      return { hasFrontmatter: true, frontmatter: {}, rawFrontmatter: rawYaml, body }
    }
    if (isPlainObject(parsed)) {
      return { hasFrontmatter: true, frontmatter: parsed, rawFrontmatter: rawYaml, body }
    }
  } catch {
    // Malformed YAML frontmatter: treat whole document as body
  }
  return { hasFrontmatter: false, frontmatter: null, rawFrontmatter: '', body: normalized }
}

function mergeTagsSet3Way(baseTags: unknown, localTags: unknown, remoteTags: unknown): string[] {
  const toList = (v: unknown): string[] =>
    Array.isArray(v) ? v.map((item) => String(item)) : []
  const b = toList(baseTags)
  const l = toList(localTags)
  const r = toList(remoteTags)
  const { ids } = mergeOrderedIdList(b, l, r)
  return ids
}

function isMarkdownTableOrFenceLine(line: string): boolean {
  const trimmed = line.trim()
  return (
    trimmed.startsWith('|') ||
    trimmed.startsWith('```') ||
    trimmed.startsWith('~~~')
  )
}

function segmentWords(text: string, locale?: string): string[] {
  if (typeof Intl !== 'undefined' && typeof Intl.Segmenter === 'function') {
    const segmenter = new Intl.Segmenter(locale || 'en', { granularity: 'word' })
    const out: string[] = []
    for (const part of segmenter.segment(text)) {
      out.push(part.segment)
    }
    return out
  }
  return text.split(/(\s+)/).filter((s) => s.length > 0)
}

/**
 * Attempts token-level 3-way merge on a single prose line.
 * Accepts ONLY when 0 token conflicts AND changed spans from different sides
 * are separated by at least 2 unchanged non-whitespace anchor tokens.
 */
function tryWordLevelProseMerge(
  baseLine: string,
  localLine: string,
  remoteLine: string,
  locale?: string,
): string | null {
  const oTokens = segmentWords(baseLine, locale)
  const aTokens = segmentWords(localLine, locale)
  const bTokens = segmentWords(remoteLine, locale)

  const regions = diff3MergeRegions(aTokens, oTokens, bTokens)

  const mergedTokens: string[] = []
  let lastChangeSide: 'a' | 'b' | 'both' | null = null
  let unchangedAnchorCount = 0

  for (const region of regions) {
    if (region.stable) {
      if (region.buffer === 'o') {
        for (const tok of region.bufferContent) {
          mergedTokens.push(tok)
          if (tok.trim().length > 0) {
            unchangedAnchorCount += 1
          }
        }
      } else {
        const side = region.buffer
        if (lastChangeSide !== null && lastChangeSide !== side && unchangedAnchorCount < 2) {
          return null
        }
        for (const tok of region.bufferContent) {
          mergedTokens.push(tok)
        }
        lastChangeSide = side
        unchangedAnchorCount = 0
      }
    } else {
      // False conflict where both sides produced the exact same tokens
      if (arraysEqual(region.aContent, region.bContent)) {
        for (const tok of region.aContent) {
          mergedTokens.push(tok)
        }
        lastChangeSide = 'both'
        unchangedAnchorCount = 0
      } else {
        return null
      }
    }
  }

  return mergedTokens.join('')
}

export function mergeMarkdown3Way(
  base: string,
  local: string,
  remote: string,
  locale?: string,
): Merge3WayResult<string> {
  const conflicts: MergeConflictItem[] = []
  let autoMergedCount = 0

  const bSplit = splitMarkdownFrontmatter(base)
  const lSplit = splitMarkdownFrontmatter(local)
  const rSplit = splitMarkdownFrontmatter(remote)

  let mergedFrontmatterPrefix = ''
  if (bSplit.hasFrontmatter || lSplit.hasFrontmatter || rSplit.hasFrontmatter) {
    const bFm = bSplit.frontmatter ?? {}
    const lFm = lSplit.frontmatter ?? {}
    const rFm = rSplit.frontmatter ?? {}
    const allKeys = new Set([...Object.keys(bFm), ...Object.keys(lFm), ...Object.keys(rFm)])
    const mergedFm: Record<string, unknown> = {}

    for (const key of allKeys) {
      const hasB = key in bFm
      const hasL = key in lFm
      const hasR = key in rFm
      const bVal = hasB ? bFm[key] : undefined
      const lVal = hasL ? lFm[key] : undefined
      const rVal = hasR ? rFm[key] : undefined

      if (deepEqual(lVal, rVal)) {
        if (hasL) mergedFm[key] = deepClone(lVal)
        if (!deepEqual(lVal, bVal)) autoMergedCount += 1
        continue
      }
      if (deepEqual(lVal, bVal)) {
        if (hasR) mergedFm[key] = deepClone(rVal)
        autoMergedCount += 1
        continue
      }
      if (deepEqual(rVal, bVal)) {
        if (hasL) mergedFm[key] = deepClone(lVal)
        autoMergedCount += 1
        continue
      }
      if (key === 'tags' && (Array.isArray(lVal) || Array.isArray(rVal))) {
        mergedFm[key] = mergeTagsSet3Way(bVal, lVal, rVal)
        autoMergedCount += 1
        continue
      }
      // Frontmatter key conflict
      if (hasL) mergedFm[key] = deepClone(lVal)
      conflicts.push({
        id: `frontmatter:${key}`,
        label: `frontmatter.${key}`,
        base: stringifyBrief(bVal),
        local: stringifyBrief(lVal),
        remote: stringifyBrief(rVal),
      })
    }

    if (Object.keys(mergedFm).length > 0) {
      const yamlText = stringifyYaml(mergedFm).trimEnd()
      mergedFrontmatterPrefix = `---\n${yamlText}\n---\n`
    }
  }

  const baseLines = bSplit.body.split('\n')
  const localLines = lSplit.body.split('\n')
  const remoteLines = rSplit.body.split('\n')

  // Count stable non-base regions from diff3MergeRegions for accurate autoMergedCount
  const rawRegions = diff3MergeRegions(localLines, baseLines, remoteLines)
  for (const reg of rawRegions) {
    if (reg.stable && reg.buffer !== 'o') {
      autoMergedCount += 1
    } else if (!reg.stable && arraysEqual(reg.aContent, reg.bContent)) {
      autoMergedCount += 1
    }
  }

  const blocks = diff3Merge(localLines, baseLines, remoteLines, {
    excludeFalseConflicts: true,
  })

  const mergedLines: string[] = []
  let inFence = false

  const trackFence = (lines: string[]) => {
    for (const line of lines) {
      const trimmed = line.trim()
      if (trimmed.startsWith('```') || trimmed.startsWith('~~~')) {
        inFence = !inFence
      }
    }
  }

  for (const block of blocks) {
    if (block.ok !== undefined) {
      mergedLines.push(...block.ok)
      trackFence(block.ok)
      continue
    }

    const { o, a, b, oIndex } = block.conflict
    const o0 = o[0]
    const a0 = a[0]
    const b0 = b[0]
    const isSingleLine =
      o.length === 1 &&
      a.length === 1 &&
      b.length === 1 &&
      o0 !== undefined &&
      a0 !== undefined &&
      b0 !== undefined
    const canRefineWordLevel =
      isSingleLine &&
      !inFence &&
      !isMarkdownTableOrFenceLine(o0) &&
      !isMarkdownTableOrFenceLine(a0) &&
      !isMarkdownTableOrFenceLine(b0)

    if (canRefineWordLevel) {
      const refined = tryWordLevelProseMerge(o0, a0, b0, locale)
      if (refined !== null) {
        mergedLines.push(refined)
        autoMergedCount += 1
        continue
      }
    }

    // Keep local lines in merged output and emit conflict
    mergedLines.push(...a)
    trackFence(a)
    conflicts.push({
      id: `line:${oIndex + 1}`,
      label: `Line ${oIndex + 1}`,
      base: o.join('\n'),
      local: a.join('\n'),
      remote: b.join('\n'),
    })
  }

  const mergedBody = mergedLines.join('\n')
  const merged = mergedFrontmatterPrefix ? `${mergedFrontmatterPrefix}${mergedBody}` : mergedBody

  return {
    merged,
    hasConflicts: conflicts.length > 0,
    conflicts,
    autoMergedCount,
  }
}

// ============================================================================
// 2. Univer Workbook 3-Way Merger (kanri.univer.v1)
// ============================================================================

interface UniverCell {
  v?: unknown
  f?: unknown
  t?: unknown
  p?: unknown
  s?: unknown
  custom?: unknown
  [key: string]: unknown
}

interface UniverSheet {
  id?: string
  name?: string
  cellData?: Record<string, Record<string, UniverCell | null>>
  [key: string]: unknown
}

interface UniverWorkbook {
  id?: string
  name?: string
  sheetOrder?: string[]
  sheets?: Record<string, UniverSheet>
  styles?: Record<string, unknown>
  [key: string]: unknown
}

function colIndexToA1(col: number): string {
  let n = col + 1
  let result = ''
  while (n > 0) {
    const rem = (n - 1) % 26
    result = String.fromCharCode(65 + rem) + result
    n = Math.floor((n - 1) / 26)
  }
  return result || 'A'
}

function extractValueUnit(cell: UniverCell | null | undefined): Record<string, unknown> {
  if (!cell) return {}
  const unit: Record<string, unknown> = {}
  if (cell.v !== undefined) unit.v = cell.v
  if (cell.f !== undefined) unit.f = cell.f
  if (cell.t !== undefined) unit.t = cell.t
  if (cell.p !== undefined) unit.p = cell.p
  return unit
}

function extractStyleUnit(cell: UniverCell | null | undefined): Record<string, unknown> {
  if (!cell) return {}
  const unit: Record<string, unknown> = {}
  if (cell.s !== undefined) unit.s = cell.s
  if (cell.custom !== undefined) unit.custom = cell.custom
  return unit
}

function formatCellValue(unit: Record<string, unknown>): string {
  if (typeof unit.f === 'string' && unit.f.length > 0) return unit.f
  if (unit.v !== undefined && unit.v !== null) return String(unit.v)
  if (unit.p !== undefined) return stringifyBrief(unit.p)
  return ''
}

function parseJsonSafe<T>(raw: string): T | null {
  try {
    return JSON.parse(raw) as T
  } catch {
    return null
  }
}

export function mergeUniverWorkbook3Way(
  baseJson: string,
  localJson: string,
  remoteJson: string,
): Merge3WayResult<string> {
  const bWb = parseJsonSafe<UniverWorkbook>(baseJson)
  const lWb = parseJsonSafe<UniverWorkbook>(localJson)
  const rWb = parseJsonSafe<UniverWorkbook>(remoteJson)

  if (!bWb || !lWb || !rWb) {
    return {
      merged: localJson,
      hasConflicts: true,
      conflicts: [
        {
          id: 'univer:parse',
          label: 'Workbook JSON',
          base: baseJson,
          local: localJson,
          remote: remoteJson,
        },
      ],
      autoMergedCount: 0,
    }
  }

  const conflicts: MergeConflictItem[] = []
  let autoMergedCount = 0

  const bSheets = bWb.sheets ?? {}
  const lSheets = lWb.sheets ?? {}
  const rSheets = rWb.sheets ?? {}

  const bOrder = Array.isArray(bWb.sheetOrder) ? bWb.sheetOrder : Object.keys(bSheets)
  const lOrder = Array.isArray(lWb.sheetOrder) ? lWb.sheetOrder : Object.keys(lSheets)
  const rOrder = Array.isArray(rWb.sheetOrder) ? rWb.sheetOrder : Object.keys(rSheets)

  // Rescue sheets that were deleted on one side but modified on the other
  const rescuedSheetIds = new Set<string>()
  for (const sid of bOrder) {
    const inL = sid in lSheets
    const inR = sid in rSheets
    if (inL && !inR && !deepEqual(bSheets[sid], lSheets[sid])) rescuedSheetIds.add(sid)
    if (!inL && inR && !deepEqual(bSheets[sid], rSheets[sid])) rescuedSheetIds.add(sid)
  }

  const orderMerge = mergeOrderedIdList(bOrder, lOrder, rOrder, rescuedSheetIds)
  if (orderMerge.changed && !arraysEqual(lOrder, rOrder)) {
    autoMergedCount += 1
  }

  const mergedSheets: Record<string, UniverSheet> = {}

  for (const sheetId of orderMerge.ids) {
    const bSheet = bSheets[sheetId]
    const lSheet = lSheets[sheetId]
    const rSheet = rSheets[sheetId]

    if (!bSheet && lSheet && !rSheet) {
      mergedSheets[sheetId] = deepClone(lSheet)
      autoMergedCount += 1
      continue
    }
    if (!bSheet && !lSheet && rSheet) {
      mergedSheets[sheetId] = deepClone(rSheet)
      autoMergedCount += 1
      continue
    }
    if (lSheet && !rSheet) {
      mergedSheets[sheetId] = deepClone(lSheet)
      continue
    }
    if (!lSheet && rSheet) {
      mergedSheets[sheetId] = deepClone(rSheet)
      autoMergedCount += 1
      continue
    }
    if (!lSheet || !rSheet) continue

    // Merge non-cellData sheet metadata
    const bMeta = { ...(bSheet ?? {}) }
    const lMeta = { ...lSheet }
    const rMeta = { ...rSheet }
    delete bMeta.cellData
    delete lMeta.cellData
    delete rMeta.cellData

    const metaMerge = mergePlainObject3Way(
      bMeta,
      lMeta,
      rMeta,
      `sheet:${sheetId}`,
      conflicts,
    )
    autoMergedCount += metaMerge.autoMergedCount

    const sheetName =
      (typeof metaMerge.merged.name === 'string' && metaMerge.merged.name) ||
      lSheet.name ||
      rSheet.name ||
      sheetId

    // Merge cellData keyed by (r, c)
    const bCells = bSheet?.cellData ?? {}
    const lCells = lSheet.cellData ?? {}
    const rCells = rSheet.cellData ?? {}

    const allRows = new Set([
      ...Object.keys(bCells),
      ...Object.keys(lCells),
      ...Object.keys(rCells),
    ])

    const mergedCellData: Record<string, Record<string, UniverCell>> = {}

    for (const rKey of allRows) {
      const bRow = bCells[rKey] ?? {}
      const lRow = lCells[rKey] ?? {}
      const rRow = rCells[rKey] ?? {}
      const allCols = new Set([
        ...Object.keys(bRow),
        ...Object.keys(lRow),
        ...Object.keys(rRow),
      ])

      for (const cKey of allCols) {
        const bCell = bRow[cKey] ?? null
        const lCell = lRow[cKey] ?? null
        const rCell = rRow[cKey] ?? null

        if (deepEqual(lCell, rCell)) {
          if (lCell) {
            if (!mergedCellData[rKey]) mergedCellData[rKey] = {}
            mergedCellData[rKey][cKey] = deepClone(lCell)
          }
          if (!deepEqual(lCell, bCell)) autoMergedCount += 1
          continue
        }
        if (deepEqual(lCell, bCell)) {
          if (rCell) {
            if (!mergedCellData[rKey]) mergedCellData[rKey] = {}
            mergedCellData[rKey][cKey] = deepClone(rCell)
          }
          autoMergedCount += 1
          continue
        }
        if (deepEqual(rCell, bCell)) {
          if (lCell) {
            if (!mergedCellData[rKey]) mergedCellData[rKey] = {}
            mergedCellData[rKey][cKey] = deepClone(lCell)
          }
          autoMergedCount += 1
          continue
        }

        // Both sides touched this cell: split atomic ValueUnit vs orthogonal StyleUnit
        const bVal = extractValueUnit(bCell)
        const lVal = extractValueUnit(lCell)
        const rVal = extractValueUnit(rCell)

        const bStyle = extractStyleUnit(bCell)
        const lStyle = extractStyleUnit(lCell)
        const rStyle = extractStyleUnit(rCell)

        let chosenVal: Record<string, unknown>
        if (deepEqual(lVal, rVal)) {
          chosenVal = deepClone(lVal)
        } else if (deepEqual(lVal, bVal)) {
          chosenVal = deepClone(rVal)
          autoMergedCount += 1
        } else if (deepEqual(rVal, bVal)) {
          chosenVal = deepClone(lVal)
          autoMergedCount += 1
        } else {
          chosenVal = deepClone(lVal)
          const rowNum = Number(rKey)
          const colNum = Number(cKey)
          const a1 =
            Number.isFinite(rowNum) && Number.isFinite(colNum)
              ? `${colIndexToA1(colNum)}${rowNum + 1}`
              : `R${rKey}C${cKey}`
          conflicts.push({
            id: `${sheetId}!${a1}`,
            label: `${sheetName}!${a1}`,
            base: formatCellValue(bVal),
            local: formatCellValue(lVal),
            remote: formatCellValue(rVal),
          })
        }

        let chosenStyle: Record<string, unknown>
        if (deepEqual(lStyle, rStyle)) {
          chosenStyle = deepClone(lStyle)
        } else if (deepEqual(lStyle, bStyle)) {
          chosenStyle = deepClone(rStyle)
          autoMergedCount += 1
        } else if (deepEqual(rStyle, bStyle)) {
          chosenStyle = deepClone(lStyle)
          autoMergedCount += 1
        } else {
          // Both changed style: merge s / custom cleanly with local precedence
          chosenStyle = {
            ...deepClone(rStyle),
            ...deepClone(lStyle),
          }
          if (isPlainObject(lStyle.custom) && isPlainObject(rStyle.custom)) {
            const subConflicts: MergeConflictItem[] = []
            chosenStyle.custom = mergePlainObject3Way(
              isPlainObject(bStyle.custom) ? bStyle.custom : {},
              lStyle.custom,
              rStyle.custom,
              '',
              subConflicts,
            ).merged
          }
          autoMergedCount += 1
        }

        const mergedCell: UniverCell = { ...chosenVal, ...chosenStyle }
        if (Object.keys(mergedCell).length > 0) {
          if (!mergedCellData[rKey]) mergedCellData[rKey] = {}
          mergedCellData[rKey][cKey] = mergedCell
        }
      }
    }

    mergedSheets[sheetId] = {
      ...(metaMerge.merged as UniverSheet),
      cellData: mergedCellData,
    }
  }

  // Merge top-level styles map cleanly
  const styleConflicts: MergeConflictItem[] = []
  const mergedStyles = mergePlainObject3Way(
    isPlainObject(bWb.styles) ? bWb.styles : {},
    isPlainObject(lWb.styles) ? lWb.styles : {},
    isPlainObject(rWb.styles) ? rWb.styles : {},
    'styles',
    styleConflicts,
  )
  autoMergedCount += mergedStyles.autoMergedCount

  const mergedWb: UniverWorkbook = {
    ...deepClone(rWb),
    ...deepClone(lWb),
    sheetOrder: orderMerge.ids,
    sheets: mergedSheets,
  }
  if (bWb.styles || lWb.styles || rWb.styles) {
    mergedWb.styles = mergedStyles.merged
  }

  return {
    merged: JSON.stringify(mergedWb),
    hasConflicts: conflicts.length > 0,
    conflicts,
    autoMergedCount,
  }
}

// ============================================================================
// 3. Excalidraw 3-Way Merger
// ============================================================================

interface ExcalidrawElementLike {
  id: string
  type?: string
  isDeleted?: boolean
  version?: number
  versionNonce?: number
  updated?: number
  [key: string]: unknown
}

interface ExcalidrawSceneLike {
  type?: string
  version?: number
  source?: string
  elements?: ExcalidrawElementLike[]
  appState?: Record<string, unknown>
  files?: Record<string, unknown>
  kanriCasAssets?: Record<string, unknown>
  [key: string]: unknown
}

const EXCALIDRAW_META_KEYS = new Set(['version', 'versionNonce', 'updated'])

function getChangedTopLevelKeys(
  baseEl: ExcalidrawElementLike,
  otherEl: ExcalidrawElementLike,
): Set<string> {
  const diffs = microdiff(baseEl, otherEl)
  const changed = new Set<string>()
  for (const d of diffs) {
    const topKey = String(d.path[0] ?? '')
    if (topKey && !EXCALIDRAW_META_KEYS.has(topKey)) {
      changed.add(topKey)
    }
  }
  return changed
}

function compareExcalidrawWinner(
  localEl: ExcalidrawElementLike,
  remoteEl: ExcalidrawElementLike,
): 'local' | 'remote' {
  const lv = typeof localEl.version === 'number' ? localEl.version : 0
  const rv = typeof remoteEl.version === 'number' ? remoteEl.version : 0
  if (lv !== rv) return lv > rv ? 'local' : 'remote'
  const ln = typeof localEl.versionNonce === 'number' ? localEl.versionNonce : 0
  const rn = typeof remoteEl.versionNonce === 'number' ? remoteEl.versionNonce : 0
  if (ln !== rn) return ln > rn ? 'local' : 'remote'
  return 'local'
}

export function mergeExcalidraw3Way(
  baseJson: string,
  localJson: string,
  remoteJson: string,
): Merge3WayResult<string> {
  const bScene = parseJsonSafe<ExcalidrawSceneLike>(baseJson)
  const lScene = parseJsonSafe<ExcalidrawSceneLike>(localJson)
  const rScene = parseJsonSafe<ExcalidrawSceneLike>(remoteJson)

  if (!bScene || !lScene || !rScene) {
    return {
      merged: localJson,
      hasConflicts: true,
      conflicts: [
        {
          id: 'excalidraw:parse',
          label: 'Excalidraw JSON',
          base: baseJson,
          local: localJson,
          remote: remoteJson,
        },
      ],
      autoMergedCount: 0,
    }
  }

  const conflicts: MergeConflictItem[] = []
  let autoMergedCount = 0

  const bEls = Array.isArray(bScene.elements) ? bScene.elements : []
  const lEls = Array.isArray(lScene.elements) ? lScene.elements : []
  const rEls = Array.isArray(rScene.elements) ? rScene.elements : []

  const bMap = new Map<string, ExcalidrawElementLike>(bEls.map((e) => [e.id, e]))
  const lMap = new Map<string, ExcalidrawElementLike>(lEls.map((e) => [e.id, e]))
  const rMap = new Map<string, ExcalidrawElementLike>(rEls.map((e) => [e.id, e]))

  // Deterministic element order: local order first, then remote-only additions
  const orderedIds: string[] = []
  const seenIds = new Set<string>()
  for (const el of lEls) {
    if (!seenIds.has(el.id)) {
      seenIds.add(el.id)
      orderedIds.push(el.id)
    }
  }
  for (const el of rEls) {
    if (!seenIds.has(el.id)) {
      seenIds.add(el.id)
      orderedIds.push(el.id)
    }
  }

  const mergedElements: ExcalidrawElementLike[] = []

  for (const id of orderedIds) {
    const bEl = bMap.get(id)
    const lEl = lMap.get(id)
    const rEl = rMap.get(id)

    // Added in local only
    if (!bEl && lEl && !rEl) {
      mergedElements.push(deepClone(lEl))
      autoMergedCount += 1
      continue
    }
    // Added in remote only
    if (!bEl && !lEl && rEl) {
      mergedElements.push(deepClone(rEl))
      autoMergedCount += 1
      continue
    }
    // Deleted by removal on one side
    if (bEl && !lEl && rEl) {
      const rChanged = getChangedTopLevelKeys(bEl, rEl)
      if (rChanged.size > 0 && !rEl.isDeleted) {
        // Edit-wins over deletion
        mergedElements.push({ ...deepClone(rEl), isDeleted: false })
        autoMergedCount += 1
      } else {
        autoMergedCount += 1
      }
      continue
    }
    if (bEl && lEl && !rEl) {
      const lChanged = getChangedTopLevelKeys(bEl, lEl)
      if (lChanged.size > 0 && !lEl.isDeleted) {
        mergedElements.push({ ...deepClone(lEl), isDeleted: false })
        autoMergedCount += 1
      } else {
        autoMergedCount += 1
      }
      continue
    }

    if (!lEl || !rEl) continue

    // Both created same id without base
    if (!bEl) {
      const winner = compareExcalidrawWinner(lEl, rEl)
      mergedElements.push(deepClone(winner === 'local' ? lEl : rEl))
      if (!deepEqual(lEl, rEl)) {
        conflicts.push({
          id: `element:${id}`,
          label: `Element ${id}`,
          local: stringifyBrief(lEl),
          remote: stringifyBrief(rEl),
        })
      }
      continue
    }

    const lChanged = getChangedTopLevelKeys(bEl, lEl)
    const rChanged = getChangedTopLevelKeys(bEl, rEl)

    if (lChanged.size === 0 && rChanged.size === 0) {
      mergedElements.push(deepClone(lEl))
      continue
    }
    if (lChanged.size === 0) {
      mergedElements.push(deepClone(rEl))
      autoMergedCount += 1
      continue
    }
    if (rChanged.size === 0) {
      mergedElements.push(deepClone(lEl))
      autoMergedCount += 1
      continue
    }

    // Edit-wins over isDeleted: true
    const lDeleted = Boolean(lEl.isDeleted) && !bEl.isDeleted
    const rDeleted = Boolean(rEl.isDeleted) && !bEl.isDeleted
    const lHasNonDeleteEdits = [...lChanged].some((k) => k !== 'isDeleted')
    const rHasNonDeleteEdits = [...rChanged].some((k) => k !== 'isDeleted')

    if (lDeleted && !lHasNonDeleteEdits && rHasNonDeleteEdits && !rDeleted) {
      mergedElements.push({ ...deepClone(rEl), isDeleted: false })
      autoMergedCount += 1
      continue
    }
    if (rDeleted && !rHasNonDeleteEdits && lHasNonDeleteEdits && !lDeleted) {
      mergedElements.push({ ...deepClone(lEl), isDeleted: false })
      autoMergedCount += 1
      continue
    }

    // Merge orthogonal properties via microdiff; resolve true collisions via (version, versionNonce)
    const winner = compareExcalidrawWinner(lEl, rEl)
    const mergedEl: ExcalidrawElementLike = deepClone(bEl)
    const allKeys = new Set([...lChanged, ...rChanged])

    for (const key of allKeys) {
      const lMod = lChanged.has(key)
      const rMod = rChanged.has(key)
      if (lMod && !rMod) {
        mergedEl[key] = deepClone(lEl[key])
      } else if (!lMod && rMod) {
        mergedEl[key] = deepClone(rEl[key])
      } else if (deepEqual(lEl[key], rEl[key])) {
        mergedEl[key] = deepClone(lEl[key])
      } else {
        // True same-property collision: resolve deterministically via (version, versionNonce)
        mergedEl[key] = deepClone(winner === 'local' ? lEl[key] : rEl[key])
        conflicts.push({
          id: `element:${id}:${key}`,
          label: `${lEl.type ?? 'element'}(${id}).${key}`,
          base: stringifyBrief(bEl[key]),
          local: stringifyBrief(lEl[key]),
          remote: stringifyBrief(rEl[key]),
        })
      }
    }

    mergedEl.version = Math.max(
      typeof lEl.version === 'number' ? lEl.version : 1,
      typeof rEl.version === 'number' ? rEl.version : 1,
    ) + 1
    mergedEl.versionNonce =
      winner === 'local' ? lEl.versionNonce ?? rEl.versionNonce : rEl.versionNonce ?? lEl.versionNonce
    mergedEl.updated = Math.max(
      typeof lEl.updated === 'number' ? lEl.updated : 0,
      typeof rEl.updated === 'number' ? rEl.updated : 0,
    )

    mergedElements.push(mergedEl)
    autoMergedCount += 1
  }

  const mergedFiles: Record<string, unknown> = {
    ...(bScene.files ?? {}),
    ...(rScene.files ?? {}),
    ...(lScene.files ?? {}),
  }
  const mergedCasAssets: Record<string, unknown> = {
    ...(bScene.kanriCasAssets ?? {}),
    ...(rScene.kanriCasAssets ?? {}),
    ...(lScene.kanriCasAssets ?? {}),
  }

  const mergedScene: ExcalidrawSceneLike = {
    ...deepClone(rScene),
    ...deepClone(lScene),
    elements: mergedElements,
    appState: {
      ...(rScene.appState ?? {}),
      ...(lScene.appState ?? {}),
    },
  }
  if (bScene.files || lScene.files || rScene.files) {
    mergedScene.files = mergedFiles
  }
  if (bScene.kanriCasAssets || lScene.kanriCasAssets || rScene.kanriCasAssets) {
    mergedScene.kanriCasAssets = mergedCasAssets
  }

  return {
    merged: JSON.stringify(mergedScene),
    hasConflicts: conflicts.length > 0,
    conflicts,
    autoMergedCount,
  }
}

// ============================================================================
// 4. MindNotes Tree 3-Way Merger (with Kleppmann Cycle-Guard)
// ============================================================================

interface MindNodeLike {
  id: string
  text: string
  note?: string
  color?: string
  icon?: string
  todo?: string
  collapsed?: boolean
  children?: MindNodeLike[]
  [key: string]: unknown
}

interface MindDocLike {
  version?: number
  layout?: string
  root: MindNodeLike
  [key: string]: unknown
}

interface FlatMindNode {
  id: string
  parentId: string | null
  childIds: string[]
  text: string
  note?: string
  color?: string
  icon?: string
  todo?: string
  collapsed?: boolean
  extra: Record<string, unknown>
}

const KNOWN_MIND_KEYS = new Set([
  'id',
  'text',
  'note',
  'color',
  'icon',
  'todo',
  'collapsed',
  'children',
])

function flattenMindTree(root: MindNodeLike): Map<string, FlatMindNode> {
  const map = new Map<string, FlatMindNode>()

  const visit = (node: MindNodeLike, parentId: string | null) => {
    const children = Array.isArray(node.children) ? node.children : []
    const extra: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(node)) {
      if (!KNOWN_MIND_KEYS.has(k)) extra[k] = deepClone(v)
    }
    map.set(node.id, {
      id: node.id,
      parentId,
      childIds: children.map((c) => c.id),
      text: node.text ?? '',
      note: node.note,
      color: node.color,
      icon: node.icon,
      todo: node.todo,
      collapsed: node.collapsed,
      extra,
    })
    for (const child of children) {
      visit(child, node.id)
    }
  }

  visit(root, null)
  return map
}

function isFlatMindAttrsModified(base: FlatMindNode, other: FlatMindNode): boolean {
  return (
    base.text !== other.text ||
    base.note !== other.note ||
    base.color !== other.color ||
    base.icon !== other.icon ||
    base.todo !== other.todo ||
    base.collapsed !== other.collapsed ||
    !deepEqual(base.extra, other.extra)
  )
}

function mergeScalarAttr<T>(b: T, l: T, r: T): { val: T; merged: boolean } {
  if (deepEqual(l, r)) return { val: l, merged: !deepEqual(l, b) }
  if (deepEqual(l, b)) return { val: r, merged: true }
  if (deepEqual(r, b)) return { val: l, merged: true }
  // Divergent non-text attribute: prefer local deterministically
  return { val: l, merged: true }
}

/**
 * Checks whether setting `parentOf[nodeId] = candidateParent` creates a cycle.
 */
function wouldCreateCycle(
  nodeId: string,
  candidateParent: string | null,
  parentOf: Map<string, string | null>,
): boolean {
  let cursor = candidateParent
  const visited = new Set<string>([nodeId])
  while (cursor !== null) {
    if (visited.has(cursor)) return true
    visited.add(cursor)
    cursor = parentOf.get(cursor) ?? null
  }
  return false
}

export function mergeMindDocument3Way(
  baseJson: string,
  localJson: string,
  remoteJson: string,
): Merge3WayResult<string> {
  const bDoc = parseJsonSafe<MindDocLike>(baseJson)
  const lDoc = parseJsonSafe<MindDocLike>(localJson)
  const rDoc = parseJsonSafe<MindDocLike>(remoteJson)

  if (!bDoc?.root || !lDoc?.root || !rDoc?.root) {
    return {
      merged: localJson,
      hasConflicts: true,
      conflicts: [
        {
          id: 'mind:parse',
          label: 'MindDocument JSON',
          base: baseJson,
          local: localJson,
          remote: remoteJson,
        },
      ],
      autoMergedCount: 0,
    }
  }

  const conflicts: MergeConflictItem[] = []
  let autoMergedCount = 0

  const bFlat = flattenMindTree(bDoc.root)
  const lFlat = flattenMindTree(lDoc.root)
  const rFlat = flattenMindTree(rDoc.root)
  const rootId = lDoc.root.id || bDoc.root.id

  const allIds = new Set([...bFlat.keys(), ...lFlat.keys(), ...rFlat.keys()])

  // Step 1: Identify nodes rescued via edit-wins (edited or has newly added descendant on surviving side)
  const rescuedIds = new Set<string>([rootId])

  const markAncestorsRescued = (startId: string, sourceMap: Map<string, FlatMindNode>) => {
    let curr: string | null = startId
    const seen = new Set<string>()
    while (curr !== null && !seen.has(curr)) {
      seen.add(curr)
      rescuedIds.add(curr)
      curr = sourceMap.get(curr)?.parentId ?? null
    }
  }

  for (const id of allIds) {
    const bN = bFlat.get(id)
    const lN = lFlat.get(id)
    const rN = rFlat.get(id)
    if (!bN && lN) markAncestorsRescued(id, lFlat)
    if (!bN && rN) markAncestorsRescued(id, rFlat)
    if (bN && lN && !rN && isFlatMindAttrsModified(bN, lN)) markAncestorsRescued(id, lFlat)
    if (bN && !lN && rN && isFlatMindAttrsModified(bN, rN)) markAncestorsRescued(id, rFlat)
  }

  // Step 2: Determine surviving nodes & merged attributes
  const mergedFlat = new Map<string, FlatMindNode>()

  for (const id of allIds) {
    const bN = bFlat.get(id)
    const lN = lFlat.get(id)
    const rN = rFlat.get(id)

    if (!bN && lN && !rN) {
      mergedFlat.set(id, deepClone(lN))
      autoMergedCount += 1
      continue
    }
    if (!bN && !lN && rN) {
      mergedFlat.set(id, deepClone(rN))
      autoMergedCount += 1
      continue
    }
    // Deleted on one side
    if (bN && !lN && rN) {
      if (rescuedIds.has(id)) {
        mergedFlat.set(id, deepClone(rN))
        autoMergedCount += 1
      } else {
        autoMergedCount += 1
      }
      continue
    }
    if (bN && lN && !rN) {
      if (rescuedIds.has(id)) {
        mergedFlat.set(id, deepClone(lN))
        autoMergedCount += 1
      } else {
        autoMergedCount += 1
      }
      continue
    }
    if (!lN || !rN) continue

    const baseRef = bN ?? lN
    let mergedText: string
    if (lN.text === rN.text) {
      mergedText = lN.text
      if (lN.text !== baseRef.text) autoMergedCount += 1
    } else if (lN.text === baseRef.text) {
      mergedText = rN.text
      autoMergedCount += 1
    } else if (rN.text === baseRef.text) {
      mergedText = lN.text
      autoMergedCount += 1
    } else {
      // Only emit conflict when both mutated `text` of the exact same nodeId differently
      mergedText = lN.text
      conflicts.push({
        id: `mind:${id}:text`,
        label: `Node ${id}`,
        base: baseRef.text,
        local: lN.text,
        remote: rN.text,
      })
    }

    const noteM = mergeScalarAttr(baseRef.note, lN.note, rN.note)
    const colorM = mergeScalarAttr(baseRef.color, lN.color, rN.color)
    const iconM = mergeScalarAttr(baseRef.icon, lN.icon, rN.icon)
    const todoM = mergeScalarAttr(baseRef.todo, lN.todo, rN.todo)
    const collapsedM = mergeScalarAttr(baseRef.collapsed, lN.collapsed, rN.collapsed)
    if (noteM.merged || colorM.merged || iconM.merged || todoM.merged || collapsedM.merged) {
      autoMergedCount += 1
    }

    // Parent selection (3-way move)
    let chosenParent: string | null | undefined
    if (lN.parentId === rN.parentId) {
      chosenParent = lN.parentId
    } else if (lN.parentId === baseRef.parentId) {
      chosenParent = rN.parentId
      autoMergedCount += 1
    } else if (rN.parentId === baseRef.parentId) {
      chosenParent = lN.parentId
      autoMergedCount += 1
    } else {
      // Both reparented the same node to different parents: deterministic tie-break (local wins)
      chosenParent = lN.parentId
    }

    const extraConflicts: MergeConflictItem[] = []
    const mergedExtra = mergePlainObject3Way(
      baseRef.extra,
      lN.extra,
      rN.extra,
      '',
      extraConflicts,
    ).merged

    mergedFlat.set(id, {
      id,
      parentId: id === rootId ? null : chosenParent,
      childIds: [],
      text: mergedText,
      note: noteM.val,
      color: colorM.val,
      icon: iconM.val,
      todo: todoM.val,
      collapsed: collapsedM.val,
      extra: mergedExtra,
    })
  }

  // Step 3: Kleppmann Cycle-Guard on parent pointers before rematerializing
  // Apply moves in deterministic nodeId order; if any parent pointer forms a cycle,
  // revert that edge to base parentId (or rootId if base parent no longer exists).
  const safeParentOf = new Map<string, string | null>()
  safeParentOf.set(rootId, null)

  const sortedNodeIds = [...mergedFlat.keys()].filter((id) => id !== rootId).sort()
  for (const id of sortedNodeIds) {
    const node = mergedFlat.get(id)!
    let candidate = node.parentId
    if (!candidate || !mergedFlat.has(candidate)) {
      candidate = rootId
    }
    if (wouldCreateCycle(id, candidate, safeParentOf)) {
      const baseParent = bFlat.get(id)?.parentId ?? rootId
      if (
        baseParent !== null &&
        mergedFlat.has(baseParent) &&
        !wouldCreateCycle(id, baseParent, safeParentOf)
      ) {
        candidate = baseParent
      } else {
        candidate = rootId
      }
      autoMergedCount += 1
    }
    safeParentOf.set(id, candidate)
    node.parentId = candidate
  }

  // Step 4: Merge childIds ordering per parent
  const childrenByParent = new Map<string, string[]>()
  for (const id of mergedFlat.keys()) {
    childrenByParent.set(id, [])
  }
  const actualChildrenSet = new Map<string, Set<string>>()
  for (const [id, parentId] of safeParentOf.entries()) {
    if (parentId !== null) {
      if (!actualChildrenSet.has(parentId)) actualChildrenSet.set(parentId, new Set())
      actualChildrenSet.get(parentId)!.add(id)
    }
  }

  for (const [parentId, childSet] of actualChildrenSet.entries()) {
    const bKids = (bFlat.get(parentId)?.childIds ?? []).filter((cid) => childSet.has(cid))
    const lKids = (lFlat.get(parentId)?.childIds ?? []).filter((cid) => childSet.has(cid))
    const rKids = (rFlat.get(parentId)?.childIds ?? []).filter((cid) => childSet.has(cid))
    const ordered = mergeOrderedIdList(bKids, lKids, rKids, childSet).ids.filter((cid) =>
      childSet.has(cid),
    )
    // Append any remaining rescued/reparented children deterministically
    const orderedSet = new Set(ordered)
    for (const cid of [...childSet].sort()) {
      if (!orderedSet.has(cid)) ordered.push(cid)
    }
    childrenByParent.set(parentId, ordered)
  }

  // Step 5: Rematerialize acyclic tree
  const buildNode = (id: string, visited: Set<string>): MindNodeLike => {
    const flat = mergedFlat.get(id)!
    visited.add(id)
    const kidIds = (childrenByParent.get(id) ?? []).filter((cid) => !visited.has(cid))
    const out: MindNodeLike = {
      ...deepClone(flat.extra),
      id: flat.id,
      text: flat.text,
      children: kidIds.map((cid) => buildNode(cid, visited)),
    }
    if (flat.note !== undefined) out.note = flat.note
    if (flat.color !== undefined) out.color = flat.color
    if (flat.icon !== undefined) out.icon = flat.icon
    if (flat.todo !== undefined) out.todo = flat.todo
    if (flat.collapsed !== undefined) out.collapsed = flat.collapsed
    return out
  }

  const layoutMerge = mergeScalarAttr(bDoc.layout, lDoc.layout, rDoc.layout)
  const mergedDoc: MindDocLike = {
    ...deepClone(rDoc),
    ...deepClone(lDoc),
    layout: layoutMerge.val,
    root: buildNode(rootId, new Set<string>()),
  }

  return {
    merged: JSON.stringify(mergedDoc),
    hasConflicts: conflicts.length > 0,
    conflicts,
    autoMergedCount,
  }
}

// ============================================================================
// 5. Forms Definition 3-Way Merger
// ============================================================================

function mergeKeyedArray3Way<T extends Record<string, unknown>>(
  baseArr: T[],
  localArr: T[],
  remoteArr: T[],
  idKey: string,
  labelPrefix: string,
  conflicts: MergeConflictItem[],
  itemMerger?: (
    b: T,
    l: T,
    r: T,
    itemId: string,
    conflicts: MergeConflictItem[],
  ) => { merged: T; autoMergedCount: number },
): { merged: T[]; autoMergedCount: number } {
  let autoMergedCount = 0
  const getId = (item: T): string => String(item[idKey] ?? item.id ?? '')

  const bMap = new Map<string, T>(baseArr.map((x) => [getId(x), x]))
  const lMap = new Map<string, T>(localArr.map((x) => [getId(x), x]))
  const rMap = new Map<string, T>(remoteArr.map((x) => [getId(x), x]))

  const bIds = baseArr.map(getId)
  const lIds = localArr.map(getId)
  const rIds = remoteArr.map(getId)

  // Rescue items edited on one side while deleted on the other
  const rescued = new Set<string>()
  for (const id of bIds) {
    const bItem = bMap.get(id)
    const lItem = lMap.get(id)
    const rItem = rMap.get(id)
    if (bItem && lItem && !rItem && !deepEqual(bItem, lItem)) rescued.add(id)
    if (bItem && !lItem && rItem && !deepEqual(bItem, rItem)) rescued.add(id)
  }

  const orderRes = mergeOrderedIdList(bIds, lIds, rIds, rescued)
  if (orderRes.changed && !arraysEqual(lIds, rIds)) {
    autoMergedCount += 1
  }

  const merged: T[] = []
  for (const id of orderRes.ids) {
    const bItem = bMap.get(id)
    const lItem = lMap.get(id)
    const rItem = rMap.get(id)

    if (!bItem && lItem && !rItem) {
      merged.push(deepClone(lItem))
      autoMergedCount += 1
      continue
    }
    if (!bItem && !lItem && rItem) {
      merged.push(deepClone(rItem))
      autoMergedCount += 1
      continue
    }
    if (lItem && !rItem) {
      merged.push(deepClone(lItem))
      continue
    }
    if (!lItem && rItem) {
      merged.push(deepClone(rItem))
      autoMergedCount += 1
      continue
    }
    if (!lItem || !rItem) continue

    if (deepEqual(lItem, rItem)) {
      merged.push(deepClone(lItem))
      if (!deepEqual(lItem, bItem)) autoMergedCount += 1
      continue
    }
    if (bItem && deepEqual(lItem, bItem)) {
      merged.push(deepClone(rItem))
      autoMergedCount += 1
      continue
    }
    if (bItem && deepEqual(rItem, bItem)) {
      merged.push(deepClone(lItem))
      autoMergedCount += 1
      continue
    }

    const baseRef = (bItem ?? {}) as T
    if (itemMerger) {
      const res = itemMerger(baseRef, lItem, rItem, id, conflicts)
      merged.push(res.merged)
      autoMergedCount += res.autoMergedCount
    } else {
      const res = mergePlainObject3Way(
        baseRef,
        lItem,
        rItem,
        `${labelPrefix}:${id}`,
        conflicts,
      )
      merged.push(res.merged as T)
      autoMergedCount += res.autoMergedCount
    }
  }

  return { merged, autoMergedCount }
}

export function mergeFormDefinition3Way<T extends Record<string, unknown>>(
  base: T,
  local: T,
  remote: T,
): Merge3WayResult<T> {
  const conflicts: MergeConflictItem[] = []
  let autoMergedCount = 0

  const bTop: Record<string, unknown> = { ...base }
  const lTop: Record<string, unknown> = { ...local }
  const rTop: Record<string, unknown> = { ...remote }

  for (const special of ['pages', 'questions', 'logicRules']) {
    delete bTop[special]
    delete lTop[special]
    delete rTop[special]
  }

  const topMerge = mergePlainObject3Way(bTop, lTop, rTop, 'form', conflicts)
  autoMergedCount += topMerge.autoMergedCount

  const mergedObj: Record<string, unknown> = { ...topMerge.merged }

  // Merge pages[] by pageId
  if (Array.isArray(base.pages) || Array.isArray(local.pages) || Array.isArray(remote.pages)) {
    const pagesRes = mergeKeyedArray3Way(
      Array.isArray(base.pages) ? (base.pages as Record<string, unknown>[]) : [],
      Array.isArray(local.pages) ? (local.pages as Record<string, unknown>[]) : [],
      Array.isArray(remote.pages) ? (remote.pages as Record<string, unknown>[]) : [],
      'pageId',
      'page',
      conflicts,
    )
    mergedObj.pages = pagesRes.merged
    autoMergedCount += pagesRes.autoMergedCount
  }

  // Merge questions[] by questionId (with nested options[] by optionId)
  if (
    Array.isArray(base.questions) ||
    Array.isArray(local.questions) ||
    Array.isArray(remote.questions)
  ) {
    const questionsRes = mergeKeyedArray3Way(
      Array.isArray(base.questions) ? (base.questions as Record<string, unknown>[]) : [],
      Array.isArray(local.questions) ? (local.questions as Record<string, unknown>[]) : [],
      Array.isArray(remote.questions) ? (remote.questions as Record<string, unknown>[]) : [],
      'questionId',
      'question',
      conflicts,
      (bQ, lQ, rQ, qId, qConflicts) => {
        const bQTop = { ...bQ }
        const lQTop = { ...lQ }
        const rQTop = { ...rQ }
        delete bQTop.options
        delete lQTop.options
        delete rQTop.options

        const qTopRes = mergePlainObject3Way(bQTop, lQTop, rQTop, `question:${qId}`, qConflicts)
        let qAuto = qTopRes.autoMergedCount
        const mergedQ: Record<string, unknown> = { ...qTopRes.merged }

        if (Array.isArray(bQ.options) || Array.isArray(lQ.options) || Array.isArray(rQ.options)) {
          const optRes = mergeKeyedArray3Way(
            Array.isArray(bQ.options) ? (bQ.options as Record<string, unknown>[]) : [],
            Array.isArray(lQ.options) ? (lQ.options as Record<string, unknown>[]) : [],
            Array.isArray(rQ.options) ? (rQ.options as Record<string, unknown>[]) : [],
            'optionId',
            `question:${qId}:option`,
            qConflicts,
          )
          mergedQ.options = optRes.merged
          qAuto += optRes.autoMergedCount
        }

        return { merged: mergedQ, autoMergedCount: qAuto }
      },
    )
    mergedObj.questions = questionsRes.merged
    autoMergedCount += questionsRes.autoMergedCount
  }

  // Merge logicRules[] by ruleId
  if (
    Array.isArray(base.logicRules) ||
    Array.isArray(local.logicRules) ||
    Array.isArray(remote.logicRules)
  ) {
    const rulesRes = mergeKeyedArray3Way(
      Array.isArray(base.logicRules) ? (base.logicRules as Record<string, unknown>[]) : [],
      Array.isArray(local.logicRules) ? (local.logicRules as Record<string, unknown>[]) : [],
      Array.isArray(remote.logicRules) ? (remote.logicRules as Record<string, unknown>[]) : [],
      'ruleId',
      'logicRule',
      conflicts,
    )
    mergedObj.logicRules = rulesRes.merged
    autoMergedCount += rulesRes.autoMergedCount
  }

  return {
    merged: mergedObj as T,
    hasConflicts: conflicts.length > 0,
    conflicts,
    autoMergedCount,
  }
}
