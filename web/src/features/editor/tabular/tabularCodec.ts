import Papa from 'papaparse'

export const MAX_VISUAL_TABULAR_ROWS = 10_000

export interface TabularDocument {
  headers: string[]
  rows: string[][]
  delimiter: ',' | '\t' | ';'
  eol: '\n' | '\r\n'
  trailingNewline: boolean
  hasBom: boolean
  wasInitiallyEmpty: boolean
  parseWarning: string | null
  exceedsVisualLimit: boolean
  totalRowCount: number
}

function detectDelimiter(name: string, text: string, mimeType?: string): ',' | '\t' | ';' {
  const lower = name.trim().toLowerCase()
  if (lower.endsWith('.tsv') || mimeType === 'text/tab-separated-values') {
    return '\t'
  }
  const firstLine = text.split(/\r?\n/, 1)[0] ?? ''
  if (!firstLine) return ','
  const tabCount = (firstLine.match(/\t/g) ?? []).length
  const commaCount = (firstLine.match(/,/g) ?? []).length
  const semiCount = (firstLine.match(/;/g) ?? []).length
  if (tabCount > commaCount && tabCount >= semiCount && tabCount > 0) return '\t'
  if (semiCount > commaCount && semiCount > 0) return ';'
  return ','
}

export function parseTabularDocument(
  rawText: string,
  filename: string,
  mimeType?: string,
): TabularDocument {
  const hasBom = rawText.startsWith('\uFEFF')
  const stripped = hasBom ? rawText.slice(1) : rawText
  const eol: '\n' | '\r\n' = stripped.includes('\r\n') ? '\r\n' : '\n'
  const trailingNewline = stripped.endsWith('\n')
  const delimiter = detectDelimiter(filename, stripped, mimeType)

  if (!stripped.trim()) {
    return {
      headers: ['Column 1', 'Column 2', 'Column 3'],
      rows: [
        ['', '', ''],
        ['', '', ''],
        ['', '', ''],
      ],
      delimiter,
      eol,
      trailingNewline: true,
      hasBom,
      wasInitiallyEmpty: true,
      parseWarning: null,
      exceedsVisualLimit: false,
      totalRowCount: 3,
    }
  }

  const parsed = Papa.parse<string[]>(stripped, {
    delimiter,
    skipEmptyLines: false,
  })

  // Trim single trailing empty row produced by trailing newline
  const rawRows = parsed.data.map((r) => r.map((c) => (c == null ? '' : String(c))))
  while (
    rawRows.length > 1 &&
    rawRows[rawRows.length - 1]!.length === 1 &&
    rawRows[rawRows.length - 1]![0] === ''
  ) {
    rawRows.pop()
  }

  const severeErr = parsed.errors.find(
    (e) => e.type === 'Quotes' || e.code === 'MissingQuotes',
  )
  const parseWarning = severeErr
    ? `Line ${(severeErr.row ?? 0) + 1}: ${severeErr.message}`
    : null

  const headerRow = rawRows[0] ?? ['Column 1']
  const dataRows = rawRows.slice(1)
  const colCount = Math.max(
    headerRow.length,
    ...dataRows.slice(0, 500).map((r) => r.length),
    1,
  )

  const normalizeWidth = (row: string[]): string[] => {
    if (row.length === colCount) return row
    if (row.length > colCount) return row.slice(0, colCount)
    return [...row, ...Array.from({ length: colCount - row.length }, () => '')]
  }

  const headers = normalizeWidth(headerRow)
  const exceedsVisualLimit = dataRows.length > MAX_VISUAL_TABULAR_ROWS
  const normalizedRows = exceedsVisualLimit
    ? []
    : dataRows.map((r) => normalizeWidth(r))

  return {
    headers,
    rows: normalizedRows,
    delimiter,
    eol,
    trailingNewline,
    hasBom,
    wasInitiallyEmpty: false,
    parseWarning,
    exceedsVisualLimit,
    totalRowCount: dataRows.length,
  }
}

export function serializeTabularDocument(doc: TabularDocument): string {
  const matrix = [doc.headers, ...doc.rows]
  const body = Papa.unparse(matrix, {
    delimiter: doc.delimiter,
    newline: doc.eol,
    quotes: false,
  })
  const withTrailing = doc.trailingNewline ? body + doc.eol : body
  return doc.hasBom ? '\uFEFF' + withTrailing : withTrailing
}

export function parseClipboardGrid(raw: string): string[][] {
  const cleaned = raw.replace(/\r\n/g, '\n').replace(/\n$/, '')
  if (!cleaned) return []
  const delimiter = cleaned.includes('\t') ? '\t' : ','
  const parsed = Papa.parse<string[]>(cleaned, { delimiter, skipEmptyLines: false })
  return parsed.data.map((r) => r.map((c) => (c == null ? '' : String(c))))
}
