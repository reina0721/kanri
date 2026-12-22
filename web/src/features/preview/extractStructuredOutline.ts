import { getFileExtension, isCsvFile, isEnvFile } from '@/lib/capabilities'
import { isIgnoreRulesFile } from '@/lib/fileTaxonomy'
import Papa from 'papaparse'

export interface StructuredOutlineItem {
  id: string
  label: string
  level: 1 | 2 | 3
  /** 1-based line number for text/code jump */
  line?: number
  /** 0-based column index for CSV horizontal jump */
  colIndex?: number
  /** Optional short kind badge (e.g. fn, class, key, col) */
  badge?: string
}

const MAX_OUTLINE_ITEMS = 120

export function extractStructuredOutline(
  name: string,
  content: string,
  mimeType?: string,
): StructuredOutlineItem[] {
  if (!content) return []
  const ext = getFileExtension(name)

  if (isCsvFile(name, mimeType)) {
    const firstLine = content.split(/\r?\n/, 1)[0] ?? ''
    if (!firstLine.trim()) return []
    const parsed = Papa.parse<string[]>(firstLine, { skipEmptyLines: true })
    const header = parsed.data?.[0] ?? []
    return header.slice(0, MAX_OUTLINE_ITEMS).map((col, idx) => ({
      id: `col-${idx}`,
      label: col.trim() || `Column ${idx + 1}`,
      level: 1,
      colIndex: idx,
      badge: `C${idx + 1}`,
    }))
  }

  const lines = content.replace(/\r\n/g, '\n').split('\n')
  const items: StructuredOutlineItem[] = []
  const push = (item: Omit<StructuredOutlineItem, 'id'>) => {
    if (items.length >= MAX_OUTLINE_ITEMS) return
    items.push({ ...item, id: `outline-${item.line ?? items.length}-${items.length}` })
  }

  if (isIgnoreRulesFile(name)) {
    lines.forEach((ln, i) => {
      const m = /^#\s+(.+)$/.exec(ln.trim())
      if (m && m[1] && m[1].trim().length >= 2) {
        push({ label: m[1].trim(), level: 1, line: i + 1, badge: '#' })
      }
    })
    return items
  }

  // Diff / patch files
  if (ext === 'diff' || ext === 'patch') {
    lines.forEach((ln, i) => {
      if (ln.startsWith('diff --git ')) {
        const parts = ln.split(' ')
        const target = (parts[3] ?? parts[2] ?? ln).replace(/^b\//, '')
        push({ label: target, level: 1, line: i + 1, badge: 'diff' })
      } else if (ln.startsWith('+++ b/')) {
        const target = ln.slice(6).trim()
        if (!items.some((it) => it.label === target)) {
          push({ label: target, level: 1, line: i + 1, badge: 'file' })
        }
      }
    })
    return items
  }

  // JSON top-level keys (with line number matching)
  if (ext === 'json' || mimeType === 'application/json') {
    lines.forEach((ln, i) => {
      const m = /^(\s{0,4})"([^"\\]{1,80})"\s*:/.exec(ln)
      if (!m) return
      const indent = m[1]?.length ?? 0
      if (indent <= 2) {
        push({ label: m[2]!, level: 1, line: i + 1, badge: 'key' })
      } else if (indent <= 4 && items.length < 60) {
        push({ label: m[2]!, level: 2, line: i + 1 })
      }
    })
    return items
  }

  // YAML top-level & second-level keys
  if (ext === 'yaml' || ext === 'yml' || mimeType === 'application/yaml' || mimeType === 'application/x-yaml') {
    lines.forEach((ln, i) => {
      if (!ln.trim() || ln.trimStart().startsWith('#')) return
      const m = /^(\s{0,2})([A-Za-z0-9_./-]+)\s*:/.exec(ln)
      if (!m) return
      const indent = m[1]?.length ?? 0
      push({
        label: m[2]!,
        level: indent === 0 ? 1 : 2,
        line: i + 1,
        badge: indent === 0 ? 'key' : undefined,
      })
    })
    return items
  }

  // TOML / INI / conf sections
  if (['toml', 'ini', 'conf', 'cfg', 'properties'].includes(ext)) {
    lines.forEach((ln, i) => {
      const m = /^\s*(\[\[?[^\]]+\]\]?)\s*$/.exec(ln)
      if (m && m[1]) {
        const clean = m[1].replace(/^\[+|\]+$/g, '')
        push({ label: clean, level: m[1].startsWith('[[') ? 2 : 1, line: i + 1, badge: 'sec' })
      }
    })
    return items
  }

  // ENV files: section comments or top-level variable keys
  if (isEnvFile(name)) {
    lines.forEach((ln, i) => {
      const trimmed = ln.trim()
      const commentHeading = /^#\s+(.+)$/.exec(trimmed)
      if (commentHeading && commentHeading[1] && commentHeading[1].trim().length >= 2) {
        push({ label: commentHeading[1].trim(), level: 1, line: i + 1, badge: '#' })
        return
      }
      const keyMatch = /^(?:export\s+)?([A-Za-z_][A-Za-z0-9_.-]*)\s*=/.exec(trimmed)
      if (keyMatch && keyMatch[1]) {
        push({ label: keyMatch[1], level: 2, line: i + 1, badge: 'env' })
      }
    })
    return items
  }

  // SQL statements
  if (ext === 'sql') {
    lines.forEach((ln, i) => {
      const m = /^\s*(CREATE|ALTER|DROP)\s+(?:OR\s+REPLACE\s+)?(TABLE|VIEW|INDEX|FUNCTION|PROCEDURE|TRIGGER)\s+(?:IF\s+NOT\s+EXISTS\s+)?([`"\w.]+)/i.exec(ln)
      if (m) {
        push({ label: m[3]!, level: 1, line: i + 1, badge: m[2]!.toLowerCase() })
      }
    })
    return items
  }

  // CSS / SCSS / LESS top-level selectors & @rules
  if (['css', 'scss', 'less'].includes(ext)) {
    lines.forEach((ln, i) => {
      const at = /^@(layer|theme|keyframes|media|mixin)\s+([^{]+)/.exec(ln)
      if (at) {
        push({ label: `@${at[1]} ${at[2]!.trim().slice(0, 48)}`, level: 1, line: i + 1 })
        return
      }
      const sel = /^([.#][A-Za-z0-9_-]{2,48})\s*\{/.exec(ln)
      if (sel) {
        push({ label: sel[1]!, level: 2, line: i + 1 })
      }
    })
    return items
  }

  // HTML headings & landmark sections
  if (ext === 'html' || ext === 'htm') {
    lines.forEach((ln, i) => {
      const h = /<h([1-3])[^>]*>([^<]{1,80})<\/h\1>/i.exec(ln)
      if (h) {
        push({
          label: h[2]!.trim(),
          level: Math.min(3, Math.max(1, Number(h[1]))) as 1 | 2 | 3,
          line: i + 1,
          badge: `h${h[1]}`,
        })
      }
    })
    return items
  }

  // Go
  if (ext === 'go') {
    lines.forEach((ln, i) => {
      const typ = /^type\s+([A-Za-z_]\w*)\s+(struct|interface|\w+)/.exec(ln)
      if (typ) {
        push({ label: typ[1]!, level: 1, line: i + 1, badge: typ[2] === 'interface' ? 'iface' : 'type' })
        return
      }
      const fn = /^func\s+(?:\([^)]*\)\s+)?([A-Za-z_]\w*)\s*\(/.exec(ln)
      if (fn) {
        const isMethod = ln.startsWith('func (')
        push({ label: fn[1]!, level: isMethod ? 2 : 1, line: i + 1, badge: isMethod ? 'mtd' : 'fn' })
      }
    })
    return items
  }

  // Python
  if (ext === 'py') {
    lines.forEach((ln, i) => {
      const cls = /^class\s+([A-Za-z_]\w*)/.exec(ln)
      if (cls) {
        push({ label: cls[1]!, level: 1, line: i + 1, badge: 'cls' })
        return
      }
      const fn = /^(\s{0,4})(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(/.exec(ln)
      if (fn) {
        push({ label: fn[2]!, level: fn[1] ? 2 : 1, line: i + 1, badge: 'def' })
      }
    })
    return items
  }

  // Rust
  if (ext === 'rs') {
    lines.forEach((ln, i) => {
      const item = /^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(fn|struct|enum|trait|impl|mod)\s+([A-Za-z_]\w*)/.exec(ln)
      if (item) {
        const kind = item[1]!
        push({ label: item[2]!, level: kind === 'fn' ? 2 : 1, line: i + 1, badge: kind })
      }
    })
    return items
  }

  // TypeScript / JavaScript / Java / C# / C++ / Swift / Kotlin / PHP / Ruby / Shell
  lines.forEach((ln, i) => {
    const tsType = /^(?:export\s+(?:default\s+)?)?(interface|type|class|enum)\s+([A-Za-z_$][\w$]*)/.exec(ln)
    if (tsType) {
      push({ label: tsType[2]!, level: 1, line: i + 1, badge: tsType[1]!.slice(0, 4) })
      return
    }
    const tsFn = /^(?:export\s+(?:default\s+)?)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*[<(]/.exec(ln)
    if (tsFn) {
      push({ label: tsFn[1]!, level: 1, line: i + 1, badge: 'fn' })
      return
    }
    const arrow = /^export\s+(?:const|let)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:\(|[A-Za-z_$][\w$]*\s*=>)/.exec(ln)
    if (arrow) {
      push({ label: arrow[1]!, level: 2, line: i + 1, badge: 'const' })
      return
    }
    const shFn = /^([A-Za-z_][\w-]*)\s*\(\)\s*\{/.exec(ln)
    if (shFn) {
      push({ label: shFn[1]!, level: 1, line: i + 1, badge: 'fn' })
    }
  })

  return items
}
