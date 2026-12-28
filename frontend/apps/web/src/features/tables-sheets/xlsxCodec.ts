'use client'

import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate'

export interface ParsedSheetMatrix {
  sheetName: string
  rows: Array<Array<string | number>>
}

function escapeXml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

function colIndexToLetter(colIdx: number): string {
  let n = colIdx + 1
  let out = ''
  while (n > 0) {
    const rem = (n - 1) % 26
    out = String.fromCharCode(65 + rem) + out
    n = Math.floor((n - 1) / 26)
  }
  return out
}

function colLetterToIndex(letters: string): number {
  let idx = 0
  for (let i = 0; i < letters.length; i += 1) {
    idx = idx * 26 + (letters.charCodeAt(i) - 64)
  }
  return Math.max(0, idx - 1)
}

function parseCellRef(ref: string): { row: number; col: number } | null {
  const match = /^([A-Z]+)(\d+)$/i.exec(ref.trim())
  if (!match) return null
  const col = colLetterToIndex(match[1]!.toUpperCase())
  const row = Math.max(0, parseInt(match[2]!, 10) - 1)
  return { row, col }
}

/**
 * Generates a standards-compliant OOXML .xlsx binary blob from sheet matrices (client-side via fflate).
 */
export function encodeSheetsToXlsxBlob(sheets: ParsedSheetMatrix[]): Blob {
  const safeSheets =
    sheets.length > 0 ? sheets : [{ sheetName: 'Sheet1', rows: [] as Array<Array<string | number>> }]

  const files: Record<string, Uint8Array> = {}

  const contentTypesOverrides = safeSheets
    .map(
      (_, idx) =>
        `<Override PartName="/xl/worksheets/sheet${idx + 1}.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`,
    )
    .join('')

  files['[Content_Types].xml'] = strToU8(
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
      `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
      `<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
      `<Default Extension="xml" ContentType="application/xml"/>` +
      `<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
      contentTypesOverrides +
      `</Types>`,
  )

  files['_rels/.rels'] = strToU8(
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
      `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
      `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
      `</Relationships>`,
  )

  const sheetNodes = safeSheets
    .map((sh, idx) => {
      const cleanName = (sh.sheetName || `Sheet${idx + 1}`).replace(/[\\/?*[\]:]/g, '_').slice(0, 31)
      return `<sheet name="${escapeXml(cleanName)}" sheetId="${idx + 1}" r:id="rId${idx + 1}"/>`
    })
    .join('')

  files['xl/workbook.xml'] = strToU8(
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
      `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
      `<sheets>${sheetNodes}</sheets>` +
      `</workbook>`,
  )

  const wbRels = safeSheets
    .map(
      (_, idx) =>
        `<Relationship Id="rId${idx + 1}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet${idx + 1}.xml"/>`,
    )
    .join('')

  files['xl/_rels/workbook.xml.rels'] = strToU8(
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
      `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${wbRels}</Relationships>`,
  )

  safeSheets.forEach((sh, idx) => {
    const rowXmlParts: string[] = []
    sh.rows.forEach((row, rIdx) => {
      const cellXmlParts: string[] = []
      row.forEach((val, cIdx) => {
        if (val === '' || val === null || val === undefined) return
        const ref = `${colIndexToLetter(cIdx)}${rIdx + 1}`
        if (typeof val === 'number' && Number.isFinite(val)) {
          cellXmlParts.push(`<c r="${ref}"><v>${val}</v></c>`)
        } else {
          const text = String(val)
          if (text.startsWith('=')) {
            cellXmlParts.push(`<c r="${ref}"><f>${escapeXml(text.slice(1))}</f></c>`)
          } else {
            cellXmlParts.push(
              `<c r="${ref}" t="inlineStr"><is><t xml:space="preserve">${escapeXml(text)}</t></is></c>`,
            )
          }
        }
      })
      if (cellXmlParts.length > 0) {
        rowXmlParts.push(`<row r="${rIdx + 1}">${cellXmlParts.join('')}</row>`)
      }
    })

    files[`xl/worksheets/sheet${idx + 1}.xml`] = strToU8(
      `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
        `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
        `<sheetData>${rowXmlParts.join('')}</sheetData>` +
        `</worksheet>`,
    )
  })

  const zipped = zipSync(files, { level: 6 })
  const bytes = new Uint8Array(zipped.byteLength)
  bytes.set(zipped)
  return new Blob([bytes.buffer], {
    type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  })
}

/**
 * Parses an OOXML .xlsx file ArrayBuffer into a 2D sheet matrix in the browser.
 */
export function decodeXlsxBuffer(buffer: ArrayBuffer, fallbackName = 'Sheet1'): ParsedSheetMatrix {
  const entries = unzipSync(new Uint8Array(buffer))
  const parser = new DOMParser()

  // 1. Parse sharedStrings if present
  const sharedStrings: string[] = []
  const ssEntry = entries['xl/sharedStrings.xml']
  if (ssEntry) {
    const ssDoc = parser.parseFromString(strFromU8(ssEntry), 'application/xml')
    const siNodes = Array.from(ssDoc.getElementsByTagName('si'))
    for (const si of siNodes) {
      const tNodes = Array.from(si.getElementsByTagName('t'))
      sharedStrings.push(tNodes.map((n) => n.textContent ?? '').join(''))
    }
  }

  // 2. Find first sheet name from workbook.xml
  let sheetName = fallbackName
  const wbEntry = entries['xl/workbook.xml']
  if (wbEntry) {
    const wbDoc = parser.parseFromString(strFromU8(wbEntry), 'application/xml')
    const firstSheet = wbDoc.getElementsByTagName('sheet')[0]
    const n = firstSheet?.getAttribute('name')
    if (n) sheetName = n
  }

  // 3. Parse first worksheet XML
  const sheetKey =
    entries['xl/worksheets/sheet1.xml']
      ? 'xl/worksheets/sheet1.xml'
      : Object.keys(entries).find((k) => /^xl\/worksheets\/sheet\d+\.xml$/i.test(k))

  if (!sheetKey || !entries[sheetKey]) {
    return { sheetName, rows: [] }
  }

  const wsDoc = parser.parseFromString(strFromU8(entries[sheetKey]!), 'application/xml')
  const rowNodes = Array.from(wsDoc.getElementsByTagName('row'))

  const gridMap = new Map<number, Map<number, string | number>>()
  let maxRow = -1
  let maxCol = -1

  for (const rNode of rowNodes) {
    const explicitRowIdx = Math.max(0, parseInt(rNode.getAttribute('r') || '1', 10) - 1)
    const cNodes = Array.from(rNode.getElementsByTagName('c'))
    cNodes.forEach((cNode, fallbackCol) => {
      const refAttr = cNode.getAttribute('r')
      const coord = refAttr ? parseCellRef(refAttr) : { row: explicitRowIdx, col: fallbackCol }
      if (!coord) return
      const cellType = cNode.getAttribute('t') || ''
      const fNode = cNode.getElementsByTagName('f')[0]
      const vNode = cNode.getElementsByTagName('v')[0]
      const isNode = cNode.getElementsByTagName('is')[0]

      let cellVal: string | number = ''
      if (fNode?.textContent) {
        cellVal = `=${fNode.textContent}`
      } else if (cellType === 's' && vNode?.textContent) {
        const idx = parseInt(vNode.textContent, 10)
        cellVal = sharedStrings[idx] ?? ''
      } else if (cellType === 'inlineStr' && isNode) {
        const tNodes = Array.from(isNode.getElementsByTagName('t'))
        cellVal = tNodes.map((n) => n.textContent ?? '').join('')
      } else if (cellType === 'b' && vNode?.textContent) {
        cellVal = vNode.textContent === '1' ? 'TRUE' : 'FALSE'
      } else if (vNode?.textContent !== undefined && vNode?.textContent !== null) {
        const raw = vNode.textContent
        const num = Number(raw)
        cellVal = cellType !== 'str' && raw.trim() !== '' && Number.isFinite(num) ? num : raw
      }

      if (cellVal === '') return
      maxRow = Math.max(maxRow, coord.row)
      maxCol = Math.max(maxCol, coord.col)
      let rowBucket = gridMap.get(coord.row)
      if (!rowBucket) {
        rowBucket = new Map()
        gridMap.set(coord.row, rowBucket)
      }
      rowBucket.set(coord.col, cellVal)
    })
  }

  const rows: Array<Array<string | number>> = []
  for (let r = 0; r <= maxRow; r += 1) {
    const rowBucket = gridMap.get(r)
    const line: Array<string | number> = []
    for (let c = 0; c <= maxCol; c += 1) {
      line.push(rowBucket?.get(c) ?? '')
    }
    rows.push(line)
  }

  return { sheetName, rows }
}
