import type { SpaceNode } from '@/lib/api/types'

export interface PreviewSessionPayload {
  nodeId: string
  versionNo: number
  filename: string
  mimeType: string
  previewKind: string
  sizeBytes: number
  streamUrl: string
  rawStreamUrl?: string
  expiresAt: string
  watermarkEnabled: boolean
  watermarkText?: string
  canDownload: boolean
}

export interface DownloadSessionPayload {
  nodeId: string
  versionNo: number
  filename: string
  mimeType: string
  sha256?: string
  sizeBytes?: number
  downloadUrl: string
  expiresAt?: string
}

export interface ShareAccessPayload {
  shareId: string
  spaceId: string
  nodeId: string
  name: string
  kind: 'folder' | 'file' | string
  mode: 'preview_only' | 'preview_and_download' | string
  mimeType?: string
  previewKind?: string
  sizeBytes?: number
  previewUrl?: string
  rawStreamUrl?: string
  downloadUrl?: string
  expiresAt?: string | null
  streamExpiresAt?: string
  watermarkEnabled?: boolean
  watermarkText?: string
  viewToken?: string
  viewExpiresAt?: string
}

export interface OutlineItem {
  title: string
  level: number
  page?: number
}

export interface DocumentMeta {
  title?: string
  author?: string
  subject?: string
  formatGroup?: string
  pageCount?: number
  sheetCount?: number
  slideCount?: number
  sheetNames?: string[]
  outline?: OutlineItem[]
  passwordProtected?: boolean
}

export interface PreviewArtifactStatus {
  sourceSha256: string
  status: 'none' | 'pending' | 'processing' | 'ready' | 'failed' | 'unsupported' | string
  pdfBlobHash?: string
  thumbBlobHash?: string
  pageCount: number
  converterEngine?: string
  engineVersion?: string
  renderProfileHash?: string
  errorCode?: string
  errorDetail?: string
  sourceFilename?: string
  sourceMimeType?: string
  docMeta?: DocumentMeta
  rasterEnforced?: boolean
  deliveryMode?: 'pdf_range' | 'paged_pdf' | 'paged_raster' | string
  ocrStatus?: string
  ocrEngine?: string
  ocrUpdatedAt?: string
  updatedAt?: string
}

export interface MergedRange {
  startRow: number
  startCol: number
  endRow: number
  endCol: number
}

export interface FrozenPane {
  rows: number
  cols: number
}

export interface SheetInfo {
  index: number
  name: string
  hidden?: boolean
  rowCount: number
  colCount: number
  truncated?: boolean
  frozen: FrozenPane
  mergedRanges?: MergedRange[]
  colWidths?: number[]
}

export interface SpreadsheetMeta {
  format: string
  totalSheets: number
  hiddenSheetCount?: number
  sheets: SheetInfo[]
}

export interface SpreadsheetCell {
  col: number
  value: string
  formula?: string
  align?: string
  bold?: boolean
  bgColor?: string
  fgColor?: string
  type?: string
}

export interface SpreadsheetRow {
  rowNumber: number
  cells: SpreadsheetCell[]
}

export interface SpreadsheetRowsPage {
  sheetIndex: number
  sheetName: string
  offset: number
  limit: number
  totalRows: number
  matchedRows: number
  colCount: number
  hasMore: boolean
  truncated?: boolean
  rows: SpreadsheetRow[]
}

export interface SlideMeta {
  index: number
  title?: string
  notes?: string
}

export interface SlidesMeta {
  format: string
  slideCount: number
  aspectRatio: string
  widthPt?: number
  heightPt?: number
  slides: SlideMeta[]
}

export interface PreviewSiteConfig {
  enabled: boolean
  watermarkEnabled: boolean
  watermarkOpacity?: number
  watermarkRotation?: number
  watermarkFontSize?: number
  maxPages?: number
  pollTimeoutSeconds?: number
  zipPreviewMaxMb?: number
  csvPreviewMaxRows?: number
  secureRasterMode?: 'off' | 'sensitivity_driven' | 'preview_only' | 'always' | string
  watermarkDeliveryMode?: 'tiered' | 'server_always' | string
  officeClientViewerMode?: 'disabled' | 'download_allowed_only' | 'always_with_overlay' | string
  officeClientMaxFileMb?: number
  officeClientPrefer?: boolean
  officeServerRenderEnabled?: boolean
  defaultSpreadsheetView?: 'grid' | 'pdf' | string
  defaultPresentationView?: 'slides' | 'pdf' | string
  spreadsheetMaxFileMb?: number
  spreadsheetMaxRowsPerSheet?: number
  spreadsheetMaxCols?: number
  spreadsheetPageSize?: number
  hideHiddenSheetsOnPreviewOnly?: boolean
  hideFormulasOnPreviewOnly?: boolean
  enabledFormats?: string[]
  disabledFormats?: string[]
  emailBlockRemoteImages?: boolean
  streamGrantTtlSeconds?: number
  maxInlineTextBytes?: number
}

export interface PreviewOutlineEntry {
  title: string
  level: 1 | 2 | 3
  page?: number
  line?: number
  badge?: string
  onSelect: () => void
}

export interface SharePreviewContext {
  token: string
  password?: string
  viewToken?: string
  allowDownload?: boolean
  watermarkText?: string
}

export interface FilePreviewStageProps {
  spaceId?: string
  node: SpaceNode
  versionNo?: number
  searchQuery?: string
  shareContext?: SharePreviewContext
  onConvertedToSuite?: (createdNode: SpaceNode) => void
  embeddedInNodeShell?: boolean
}
