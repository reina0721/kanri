/**
 * Pure, deterministic, ReDoS-free .gitignore-compatible upload filter engine.
 *
 * Supports standard .gitignore syntax:
 * - Blank lines & `#` comments (escaped `\#` matches literal `#`)
 * - Trailing `/` limits rule to directories (excluding all descendants)
 * - Leading `/` or internal `/` anchors pattern relative to rule base directory
 * - Wildcards `*` (non-slash), `?` (single non-slash), `[abc]` character classes, `**`
 * - Negation `!pattern` to re-include previously ignored files (respecting git parent-dir rule)
 *
 * Safety invariants:
 * - Zero dynamic RegExp compilation from arbitrary user strings (uses bounded linear DP segment matcher)
 * - Strict caps: max 64 KiB text, max 1000 lines, max 512 chars/line
 */

export type UploadIgnorePresetId =
  | 'secrets'
  | 'os_junk'
  | 'vcs_build'
  | 'ide_meta'
  | 'media_temp'

export type UploadPreflightMode = 'smart' | 'always' | 'silent'

export type IgnoreRuleLayer =
  | 'preset'
  | 'global'
  | 'space_shared'
  | 'space_personal'
  | 'space_file'
  | 'local_file'
  | 'size_limit'

export type UploadRiskLevel = 'secret' | 'vcs' | 'junk' | 'large'

export interface UploadIgnorePreset {
  id: UploadIgnorePresetId
  defaultEnabled: boolean
  riskLevel?: UploadRiskLevel
  patterns: string
}

export const DEFAULT_ENABLED_PRESETS: UploadIgnorePresetId[] = [
  'secrets',
  'os_junk',
  'vcs_build',
]

export const UPLOAD_IGNORE_PRESETS: readonly UploadIgnorePreset[] = [
  {
    id: 'secrets',
    defaultEnabled: true,
    riskLevel: 'secret',
    patterns: [
      '# Private keys, credentials & environment secrets',
      '.env',
      '.env.*',
      '!.env.example',
      '!.env.sample',
      '!.env.template',
      '*.pem',
      '*.key',
      '*.p12',
      '*.pfx',
      '*.jks',
      '*.keystore',
      'id_rsa',
      'id_rsa.*',
      'id_ed25519',
      'id_ed25519.*',
      '.npmrc',
      '.pypirc',
      '.netrc',
      '*credentials*.json',
      '*service-account*.json',
      'secrets.yaml',
      'secrets.yml',
      'secrets.json',
    ].join('\n'),
  },
  {
    id: 'os_junk',
    defaultEnabled: true,
    riskLevel: 'junk',
    patterns: [
      '# OS & Office temporary metadata files',
      '.DS_Store',
      '._*',
      'Thumbs.db',
      'ehthumbs.db',
      'desktop.ini',
      '~$*',
      '*.swp',
      '*.swo',
      '*.tmp',
      '.Spotlight-V100/',
      '.Trashes/',
      '$RECYCLE.BIN/',
    ].join('\n'),
  },
  {
    id: 'vcs_build',
    defaultEnabled: true,
    riskLevel: 'vcs',
    patterns: [
      '# Version control & build dependency trees',
      '.git/',
      '.svn/',
      '.hg/',
      'node_modules/',
      'bower_components/',
      'dist/',
      'build/',
      '.next/',
      '.nuxt/',
      'target/',
      '__pycache__/',
      '.venv/',
      'venv/',
      '*.pyc',
      '.pytest_cache/',
      '.mypy_cache/',
      '.cache/',
      'coverage/',
    ].join('\n'),
  },
  {
    id: 'ide_meta',
    defaultEnabled: false,
    riskLevel: 'junk',
    patterns: [
      '# IDE & editor project folders',
      '.idea/',
      '.vscode/',
      '.vs/',
      '*.iml',
      '*.suo',
      '*.user',
    ].join('\n'),
  },
  {
    id: 'media_temp',
    defaultEnabled: false,
    riskLevel: 'junk',
    patterns: [
      '# Logs, backups & crash dumps',
      '*.log',
      '*.bak',
      '*.orig',
      '*.pid',
      '*.dump',
      '*.core',
    ].join('\n'),
  },
] as const

export interface UploadIgnoreUserConfig {
  enabledPresets: UploadIgnorePresetId[]
  globalPatterns: string
  spacePatterns: Record<string, string>
  respectLocalGitignore: boolean
  respectSpaceIgnore: boolean
  preflightMode: UploadPreflightMode
}

export const DEFAULT_UPLOAD_IGNORE_CONFIG: UploadIgnoreUserConfig = {
  enabledPresets: [...DEFAULT_ENABLED_PRESETS],
  globalPatterns: '',
  spacePatterns: {},
  respectLocalGitignore: true,
  respectSpaceIgnore: true,
  preflightMode: 'smart',
}

export interface IgnoreRuleSource {
  layer: IgnoreRuleLayer
  sourceLabel: string
  /** Optional base directory relative to upload root (e.g. for nested local .gitignore) */
  baseDir?: string
  patternsText: string
  /** If true, matched files are considered enforced (non-admins cannot un-ignore) */
  enforced?: boolean
  riskLevel?: UploadRiskLevel
}

export interface CompiledRule {
  layer: IgnoreRuleLayer
  sourceLabel: string
  baseDir: string
  rawPattern: string
  lineNumber: number
  negated: boolean
  dirOnly: boolean
  anchored: boolean
  segments: string[]
  enforced: boolean
  riskLevel?: UploadRiskLevel
}

export interface IgnoreMatchReason {
  layer: IgnoreRuleLayer
  sourceLabel: string
  pattern: string
  lineNumber: number
  negated: boolean
  enforced: boolean
}

export interface IgnoreMatchResult {
  ignored: boolean
  reason?: IgnoreMatchReason
  /** True when the file should be flagged as potentially sensitive even if user overrides */
  riskLevel?: UploadRiskLevel
  enforced: boolean
}

export const MAX_RULES_BYTES = 65536
export const MAX_RULES_LINES = 1000
export const MAX_RULE_LINE_LEN = 512

export interface RuleValidationIssue {
  lineNumber: number
  code: 'line_too_long' | 'too_many_lines' | 'too_large'
}

export function validateIgnoreRulesText(raw: string): RuleValidationIssue[] {
  const issues: RuleValidationIssue[] = []
  if (raw.length > MAX_RULES_BYTES) {
    issues.push({ lineNumber: 1, code: 'too_large' })
  }
  const lines = raw.replace(/\r\n/g, '\n').split('\n')
  if (lines.length > MAX_RULES_LINES) {
    issues.push({ lineNumber: MAX_RULES_LINES + 1, code: 'too_many_lines' })
  }
  for (let i = 0; i < Math.min(lines.length, MAX_RULES_LINES); i += 1) {
    if ((lines[i] ?? '').length > MAX_RULE_LINE_LEN) {
      issues.push({ lineNumber: i + 1, code: 'line_too_long' })
    }
  }
  return issues
}

function normalizePath(raw: string): string {
  return raw
    .replace(/\\/g, '/')
    .replace(/^\/+/, '')
    .replace(/\/+$/, '')
}

function stripTrailingUnescapedSpaces(line: string): string {
  let end = line.length
  while (end > 0 && line[end - 1] === ' ') {
    if (end >= 2 && line[end - 2] === '\\') {
      // Escaped trailing space: keep space, remove escape slash later
      break
    }
    end -= 1
  }
  return line.slice(0, end).replace(/\\ /g, ' ')
}

export function parseIgnoreRuleSource(source: IgnoreRuleSource): CompiledRule[] {
  const text = source.patternsText
  if (!text || !text.trim()) return []
  const baseDir = normalizePath(source.baseDir ?? '')
  const lines = text.replace(/\r\n/g, '\n').split('\n').slice(0, MAX_RULES_LINES)
  const rules: CompiledRule[] = []

  for (let idx = 0; idx < lines.length; idx += 1) {
    const rawLine = lines[idx] ?? ''
    if (rawLine.length > MAX_RULE_LINE_LEN) continue
    const cleaned = stripTrailingUnescapedSpaces(rawLine)
    const trimmedStart = cleaned.trimStart()
    if (!trimmedStart || trimmedStart.startsWith('#')) continue

    let pattern = cleaned
    let negated = false
    if (pattern.startsWith('!')) {
      negated = true
      pattern = pattern.slice(1)
    } else if (pattern.startsWith('\\#') || pattern.startsWith('\\!')) {
      pattern = pattern.slice(1)
    }

    if (!pattern) continue

    let dirOnly = false
    if (pattern.endsWith('/')) {
      dirOnly = true
      pattern = pattern.replace(/\/+$/, '')
    }
    if (!pattern) continue

    const leadingSlash = pattern.startsWith('/')
    if (leadingSlash) {
      pattern = pattern.replace(/^\/+/, '')
    }
    if (!pattern) continue

    const hasInternalSlash = pattern.includes('/')
    const anchored = leadingSlash || hasInternalSlash
    const segments = pattern.split('/').filter(Boolean)
    if (segments.length === 0) continue

    rules.push({
      layer: source.layer,
      sourceLabel: source.sourceLabel,
      baseDir,
      rawPattern: rawLine.trim(),
      lineNumber: idx + 1,
      negated,
      dirOnly,
      anchored,
      segments,
      enforced: Boolean(source.enforced),
      riskLevel: source.riskLevel,
    })
  }

  return rules
}

/**
 * Linear-time glob segment matcher (supports `*`, `?`, `[a-z]`, `[!a-z]`, `\x` escapes).
 * Guaranteed O(N*M) worst-case with zero catastrophic regex backtracking.
 */
export function matchGlobSegment(pattern: string, value: string, caseInsensitive = true): boolean {
  const p = caseInsensitive ? pattern.toLowerCase() : pattern
  const s = caseInsensitive ? value.toLowerCase() : value
  const m = p.length
  const n = s.length

  let prev = new Uint8Array(n + 1)
  let curr = new Uint8Array(n + 1)
  prev[0] = 1

  let pi = 0
  while (pi < m) {
    curr.fill(0)
    const ch = p[pi]!

    if (ch === '*') {
      let seen = 0
      for (let si = 0; si <= n; si += 1) {
        if (prev[si]) seen = 1
        curr[si] = seen
      }
      pi += 1
    } else if (ch === '?') {
      for (let si = 1; si <= n; si += 1) {
        curr[si] = prev[si - 1]!
      }
      pi += 1
    } else if (ch === '[') {
      let close = pi + 1
      if (close < m && (p[close] === '!' || p[close] === '^')) close += 1
      if (close < m && p[close] === ']') close += 1
      while (close < m && p[close] !== ']') close += 1
      if (close >= m) {
        // Treat unclosed `[` as literal character
        for (let si = 1; si <= n; si += 1) {
          if (prev[si - 1] && s[si - 1] === '[') curr[si] = 1
        }
        pi += 1
      } else {
        const classBody = p.slice(pi + 1, close)
        const negateClass = classBody.startsWith('!') || classBody.startsWith('^')
        const expr = negateClass ? classBody.slice(1) : classBody
        for (let si = 1; si <= n; si += 1) {
          if (!prev[si - 1]) continue
          const c = s[si - 1]!
          let hit = false
          for (let ci = 0; ci < expr.length; ci += 1) {
            if (ci + 2 < expr.length && expr[ci + 1] === '-') {
              if (c >= expr[ci]! && c <= expr[ci + 2]!) {
                hit = true
                break
              }
              ci += 2
            } else if (c === expr[ci]) {
              hit = true
              break
            }
          }
          if (negateClass ? !hit : hit) curr[si] = 1
        }
        pi = close + 1
      }
    } else {
      let literal = ch
      if (ch === '\\' && pi + 1 < m) {
        literal = p[pi + 1]!
        pi += 2
      } else {
        pi += 1
      }
      for (let si = 1; si <= n; si += 1) {
        if (prev[si - 1] && s[si - 1] === literal) curr[si] = 1
      }
    }

    const tmp = prev
    prev = curr
    curr = tmp
  }

  return prev[n] === 1
}

/**
 * Matches pattern path segments (including `**`) against concrete path segments.
 * Guaranteed O(P * S) DP over segments.
 */
function matchPathSegments(
  patternSegs: readonly string[],
  pathSegs: readonly string[],
  caseInsensitive: boolean,
): boolean {
  const P = patternSegs.length
  const S = pathSegs.length
  let prev = new Uint8Array(S + 1)
  let curr = new Uint8Array(S + 1)
  prev[0] = 1

  for (let pi = 0; pi < P; pi += 1) {
    curr.fill(0)
    const pat = patternSegs[pi]!
    if (pat === '**') {
      let seen = 0
      for (let si = 0; si <= S; si += 1) {
        if (prev[si]) seen = 1
        curr[si] = seen
      }
    } else {
      for (let si = 1; si <= S; si += 1) {
        if (prev[si - 1] && matchGlobSegment(pat, pathSegs[si - 1]!, caseInsensitive)) {
          curr[si] = 1
        }
      }
    }
    const tmp = prev
    prev = curr
    curr = tmp
  }

  return prev[S] === 1
}

function ruleMatchesPath(
  rule: CompiledRule,
  fullRelPath: string,
  isDir: boolean,
  caseInsensitive: boolean,
): boolean {
  const normPath = normalizePath(fullRelPath)
  if (!normPath) return false

  // Scope check for nested rule files (e.g. local sub-directory .gitignore)
  let relToBase = normPath
  if (rule.baseDir) {
    const prefix = `${rule.baseDir}/`
    const normCmp = caseInsensitive ? normPath.toLowerCase() : normPath
    const prefCmp = caseInsensitive ? prefix.toLowerCase() : prefix
    if (!normCmp.startsWith(prefCmp)) return false
    relToBase = normPath.slice(prefix.length)
  }

  const segs = relToBase.split('/').filter(Boolean)
  if (segs.length === 0) return false

  if (rule.dirOnly && !isDir) {
    return false
  }

  if (!rule.anchored) {
    // Basename-only pattern (e.g. `*.log`, `.DS_Store`, `node_modules`)
    const lastSeg = segs[segs.length - 1]!
    return matchGlobSegment(rule.segments[0]!, lastSeg, caseInsensitive)
  }

  return matchPathSegments(rule.segments, segs, caseInsensitive)
}

export class CompiledIgnoreMatcher {
  readonly rules: CompiledRule[]
  readonly caseInsensitive: boolean
  private readonly hasAnyNegation: boolean

  constructor(sources: IgnoreRuleSource[], opts?: { caseInsensitive?: boolean }) {
    this.caseInsensitive = opts?.caseInsensitive ?? true
    const all: CompiledRule[] = []
    for (const src of sources) {
      all.push(...parseIgnoreRuleSource(src))
    }
    this.rules = all
    this.hasAnyNegation = all.some((r) => r.negated)
  }

  /**
   * Evaluates a relative path (`file` or `dir`) against the compiled rule stack,
   * respecting ancestor directory exclusion semantics (like git).
   */
  evaluate(relPath: string, isDir = false): IgnoreMatchResult {
    const norm = normalizePath(relPath)
    if (!norm) {
      return { ignored: false, enforced: false }
    }

    const parts = norm.split('/').filter(Boolean)

    // 1. Check ancestor directories first (if an ancestor dir is ignored, descendants are ignored)
    if (parts.length > 1) {
      let acc = ''
      for (let i = 0; i < parts.length - 1; i += 1) {
        acc = acc ? `${acc}/${parts[i]}` : parts[i]!
        const dirRes = this.evaluateDirect(acc, true)
        if (dirRes.ignored) {
          return dirRes
        }
      }
    }

    // 2. Evaluate the target node itself
    return this.evaluateDirect(norm, isDir)
  }

  /**
   * Safe early-pruning check during FileSystemDirectoryEntry traversal:
   * Only prune a directory if it is ignored AND no later negation rule could possibly
   * re-include the directory itself or descendants inside it.
   */
  canPruneDirectory(relDirPath: string): IgnoreMatchResult | null {
    const norm = normalizePath(relDirPath)
    if (!norm) return null
    const res = this.evaluate(norm, true)
    if (!res.ignored) return null
    if (!this.hasAnyNegation) return res

    // Check if any negation rule references this directory or a descendant inside it
    const prefix = `${norm.toLowerCase()}/`
    for (const r of this.rules) {
      if (!r.negated) continue
      const patLower = r.rawPattern.toLowerCase()
      if (patLower.includes(prefix) || patLower.includes('**')) {
        return null
      }
    }
    return res
  }

  private evaluateDirect(normPath: string, isDir: boolean): IgnoreMatchResult {
    let ignored = false
    let reason: IgnoreMatchReason | undefined
    let enforced = false
    let riskLevel: UploadRiskLevel | undefined

    for (const rule of this.rules) {
      if (!ruleMatchesPath(rule, normPath, isDir, this.caseInsensitive)) {
        continue
      }
      if (rule.negated) {
        // Non-enforced negation cannot override an enforced space rule
        if (enforced && !rule.enforced) {
          continue
        }
        ignored = false
        enforced = false
        reason = {
          layer: rule.layer,
          sourceLabel: rule.sourceLabel,
          pattern: rule.rawPattern,
          lineNumber: rule.lineNumber,
          negated: true,
          enforced: rule.enforced,
        }
      } else {
        ignored = true
        if (rule.enforced) enforced = true
        if (rule.riskLevel) riskLevel = rule.riskLevel
        reason = {
          layer: rule.layer,
          sourceLabel: rule.sourceLabel,
          pattern: rule.rawPattern,
          lineNumber: rule.lineNumber,
          negated: false,
          enforced: rule.enforced,
        }
      }
    }

    return { ignored, reason, riskLevel, enforced }
  }
}

const SECRET_FILENAME_RE =
  /(^|\/)(\.env(\..+)?|id_rsa(\..+)?|id_ed25519(\..+)?|\.npmrc|\.pypirc|\.netrc|.*\.(pem|key|p12|pfx|jks|keystore)|.*(secret|credential|private[_-]?key).*\.json)$/i
const SAFE_ENV_TEMPLATE_RE = /(^|\/)\.env\.(example|sample|template|dist)$/i

export function detectSecretRisk(relPath: string): boolean {
  const norm = normalizePath(relPath)
  if (!norm || SAFE_ENV_TEMPLATE_RE.test(norm)) return false
  return SECRET_FILENAME_RE.test(norm)
}

export interface BuildRuleStackParams {
  userConfig: UploadIgnoreUserConfig
  spaceId: string
  spaceSharedPatterns?: string
  spaceSharedPresets?: string[]
  spaceEnforced?: boolean
  spaceIgnoreFileText?: string
  localIgnoreFiles?: Array<{ baseDir: string; filename: string; content: string }>
  labels: {
    preset: (id: UploadIgnorePresetId) => string
    global: string
    spaceShared: string
    spacePersonal: string
    spaceFile: string
    localFile: (path: string) => string
  }
}

export function buildUploadIgnoreMatcher(params: BuildRuleStackParams): CompiledIgnoreMatcher {
  const sources: IgnoreRuleSource[] = []

  // Layer 1: Built-in presets (union of user-enabled & space-recommended presets)
  const activePresets = new Set<UploadIgnorePresetId>(params.userConfig.enabledPresets)
  for (const raw of params.spaceSharedPresets ?? []) {
    if (UPLOAD_IGNORE_PRESETS.some((p) => p.id === raw)) {
      activePresets.add(raw as UploadIgnorePresetId)
    }
  }
  for (const preset of UPLOAD_IGNORE_PRESETS) {
    if (!activePresets.has(preset.id)) continue
    const enforcedBySpace = Boolean(
      params.spaceEnforced && params.spaceSharedPresets?.includes(preset.id),
    )
    sources.push({
      layer: 'preset',
      sourceLabel: params.labels.preset(preset.id),
      patternsText: preset.patterns,
      enforced: enforcedBySpace,
      riskLevel: preset.riskLevel,
    })
  }

  // Layer 2: User Global Rules
  if (params.userConfig.globalPatterns.trim()) {
    sources.push({
      layer: 'global',
      sourceLabel: params.labels.global,
      patternsText: params.userConfig.globalPatterns,
    })
  }

  // Layer 3A: Space Shared Rules (from Space Settings)
  if (params.userConfig.respectSpaceIgnore && params.spaceSharedPatterns?.trim()) {
    sources.push({
      layer: 'space_shared',
      sourceLabel: params.labels.spaceShared,
      patternsText: params.spaceSharedPatterns,
      enforced: Boolean(params.spaceEnforced),
    })
  }

  // Layer 3B: Space Root .kanriignore file node
  if (params.userConfig.respectSpaceIgnore && params.spaceIgnoreFileText?.trim()) {
    sources.push({
      layer: 'space_file',
      sourceLabel: params.labels.spaceFile,
      patternsText: params.spaceIgnoreFileText,
      enforced: Boolean(params.spaceEnforced),
    })
  }

  // Layer 3C: User's Personal Rules for This Space
  const personalSpaceRules = params.userConfig.spacePatterns[params.spaceId]
  if (personalSpaceRules?.trim()) {
    sources.push({
      layer: 'space_personal',
      sourceLabel: params.labels.spacePersonal,
      patternsText: personalSpaceRules,
    })
  }

  // Layer 4: Local .gitignore / .kanriignore discovered inside uploaded folder
  // Order shallowest first, and .gitignore before .kanriignore at the same depth so .kanriignore wins
  if (params.userConfig.respectLocalGitignore && params.localIgnoreFiles?.length) {
    const sorted = [...params.localIgnoreFiles].sort((a, b) => {
      const depthA = a.baseDir ? a.baseDir.split('/').length : 0
      const depthB = b.baseDir ? b.baseDir.split('/').length : 0
      if (depthA !== depthB) return depthA - depthB
      const rankA = a.filename.toLowerCase() === '.kanriignore' ? 1 : 0
      const rankB = b.filename.toLowerCase() === '.kanriignore' ? 1 : 0
      return rankA - rankB
    })
    for (const file of sorted) {
      if (!file.content.trim()) continue
      const displayPath = file.baseDir ? `${file.baseDir}/${file.filename}` : file.filename
      sources.push({
        layer: 'local_file',
        sourceLabel: params.labels.localFile(displayPath),
        baseDir: file.baseDir,
        patternsText: file.content,
      })
    }
  }

  return new CompiledIgnoreMatcher(sources)
}

export interface SuggestedIgnoreRule {
  kind: 'exact' | 'extension' | 'directory' | 'basename'
  pattern: string
}

/**
 * Generates learnable, idiomatic .gitignore patterns from a concrete file path.
 */
export function suggestIgnorePatternsForPath(relPath: string): SuggestedIgnoreRule[] {
  const norm = normalizePath(relPath)
  if (!norm) return []
  const parts = norm.split('/').filter(Boolean)
  const filename = parts[parts.length - 1] ?? norm
  const suggestions: SuggestedIgnoreRule[] = []

  // Exact anchored path
  suggestions.push({ kind: 'exact', pattern: `/${norm}` })

  // Parent directory if nested
  if (parts.length > 1) {
    const parentDir = parts.slice(0, -1).join('/')
    suggestions.push({ kind: 'directory', pattern: `${parentDir}/` })
  }

  // File extension wildcard
  const dot = filename.lastIndexOf('.')
  if (dot > 0 && dot < filename.length - 1) {
    const ext = filename.slice(dot + 1)
    suggestions.push({ kind: 'extension', pattern: `*.${ext}` })
  } else {
    suggestions.push({ kind: 'basename', pattern: filename })
  }

  return suggestions
}

export function appendPatternToRulesText(existing: string, pattern: string): string {
  const cleanPattern = pattern.trim()
  if (!cleanPattern) return existing
  const lines = existing.replace(/\r\n/g, '\n').split('\n')
  if (lines.some((l) => l.trim() === cleanPattern)) {
    return existing
  }
  const base = existing.trimEnd()
  return base ? `${base}\n${cleanPattern}\n` : `${cleanPattern}\n`
}
