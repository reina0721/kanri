import type {
  DocTemplate,
  LifecycleStatus,
  Space,
  SpaceNode,
  SpaceStorageUsage,
} from '@/lib/api/types'
import { KanriApiError } from '@/lib/api/client'

export type Capability =
  | 'browse'
  | 'preview'
  | 'download'
  | 'create'
  | 'edit'
  | 'rename_move'
  | 'delete'
  | 'history_view'
  | 'history_restore'
  | 'sync_push'
  | 'share'
  | 'manage_acl'

export interface SpaceExtended extends Space {
  ownerAccountUsername?: string
  ownerAccountStatus?: string
  publicAccessLevel?: string
}

export interface SpaceNodeExtended extends SpaceNode {
  currentVersionNo?: number
  pinnedAt?: string | null
  ancestorIds?: string[]
  previewKind?: string
  originalPath?: string
  deletedAt?: string | null
  deletedBy?: string | null
  snippet?: string
}

export interface SpaceStorageUsageDetailed extends SpaceStorageUsage {
  logicalUsedBytes?: number
  trashUsedBytes?: number
  historyUsedBytes?: number
  uniquePhysicalBytes?: number
  totalLogicalBytes?: number
  effectiveQuotaBytes?: number
  usagePercent?: number
  warningTriggered?: boolean
  usageReconciledAt?: string
}

export interface SpaceRetentionPolicyInfo {
  policyId?: string
  name: string
  retentionDays: number
  mode?: string
}

export interface SpaceRetentionStatus {
  spaceId?: string
  legalHoldActive?: boolean
  wormActive?: boolean
  isDeleteProtected?: boolean
  legalHolds?: Array<{ holdId?: string; reason?: string; createdAt?: string }>
  wormPolicies?: SpaceRetentionPolicyInfo[]
  policies?: SpaceRetentionPolicyInfo[]
}

export interface BatchOpResult {
  processed: number
  nodeIds: string[]
  skipped?: number
}

export interface ZipArchiveSession {
  token: string
  downloadUrl: string
  archiveName?: string
  estimatedFiles: number
  skippedCount: number
  expiresAt?: string
}

export interface SensitivityLabel {
  labelId: string
  name: string
  description?: string
  color?: string
  rank?: number
  enabled?: boolean
}

export interface WebhookSubscription {
  webhookId: string
  spaceId?: string
  name: string
  url: string
  events: string[]
  enabled: boolean
  secret?: string
  secretPrefix?: string
  consecutiveFailures: number
  lastDeliveredAt?: string
  createdAt?: string
  updatedAt?: string
}

export interface WebhookDelivery {
  deliveryId: string
  webhookId: string
  eventType: string
  status: 'pending' | 'succeeded' | 'failed' | 'dead_letter' | string
  statusCode?: number
  attemptCount?: number
  errorMessage?: string
  requestBody?: string
  responseBody?: string
  createdAt?: string
  deliveredAt?: string
}

export interface PropertyFieldDef {
  key: string
  label: string
  type: string
  required?: boolean
  options?: string[]
}

export interface SpacePropertySchema {
  spaceId?: string
  fields: PropertyFieldDef[]
  updatedAt?: string
}

export interface DocTemplateExtended extends DocTemplate {
  scope?: 'space' | 'global' | string
  defaultLifecycleStatus?: LifecycleStatus | ''
  defaultCustomProperties?: Record<string, unknown>
}

export type ImportSourceFormat = 'markdown_zip' | 'notion' | 'confluence'
export type ImportConflictPolicy = 'rename' | 'skip' | 'overwrite'

export interface ImportJobReport {
  totalFiles?: number
  createdFolders?: number
  createdDocs?: number
  updatedDocs?: number
  skippedFiles?: number
  rewrittenLinks?: number
  warnings?: string[]
  errors?: string[]
}

export interface SpaceImportJob {
  importId: string
  spaceId: string
  parentId?: string
  format: ImportSourceFormat | string
  sourceBlobHash: string
  sourceFilename: string
  conflictPolicy: ImportConflictPolicy | string
  actorAccountId?: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled' | string
  stage?: string
  progressPct: number
  jobId?: string
  report?: ImportJobReport
  lastError?: string
  createdAt?: string
  updatedAt?: string
  finishedAt?: string
}

export interface MyShareItemExtended {
  shareId: string
  token?: string
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  nodeKind?: string
  mode?: 'preview_only' | 'preview_and_download' | string
  permission?: string
  accessScope?: 'internal' | 'public' | string
  hasPassword?: boolean
  active?: boolean
  revokedAt?: string | null
  expiresAt?: string | null
  viewCount?: number
  maxViews?: number
  createdAt?: string
}

export interface SharedWithMeItemExtended {
  shareId: string
  token?: string
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  nodeKind?: string
  mode?: 'preview_only' | 'preview_and_download' | string
  permission?: string
  expiresAt?: string | null
  lastAccessedAt?: string | null
  createdAt?: string
}

export interface RecentNodeItemExtended {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  name?: string
  nodeKind?: string
  kind?: string
  mimeType?: string
  path?: string
  action?: 'view' | 'edit' | string
  accessedAt?: string
  updatedAt?: string
}

export interface TagFacetItem {
  tag: string
  count: number
}

export interface ResolvedUserSummary {
  accountId: string
  username?: string
  nickname?: string
  avatar?: string
}

export function hasCapability(
  caps: readonly string[] | undefined | null,
  cap: Capability,
): boolean {
  if (!caps) return false
  return caps.includes(cap) || caps.includes('*')
}

export function getNodeVersionNo(node: SpaceNodeExtended): number {
  return node.currentVersionNo ?? node.versionNo ?? 1
}

export function isNodePinned(node: SpaceNodeExtended): boolean {
  return Boolean(node.pinned || node.pinnedAt)
}

export function isConflictError(err: unknown): boolean {
  return err instanceof KanriApiError && (err.status === 409 || err.code.includes('conflict'))
}

export function getFileExtension(name: string): string {
  const trimmed = name.trim()
  const idx = trimmed.lastIndexOf('.')
  if (idx <= 0 || idx === trimmed.length - 1) return ''
  return trimmed.slice(idx + 1).toLowerCase()
}

const UNRENDERABLE_IMAGE_EXTS = new Set([
  'heic',
  'heif',
  'psd',
  'ai',
  'raw',
  'cr2',
  'nef',
  'dng',
  'arw',
])

export function inferBrowserMimeType(name: string, rawType?: string): string {
  const clean = (rawType ?? '').trim()
  const base = clean.split(';')[0]?.trim().toLowerCase() ?? ''
  if (clean && base !== 'application/octet-stream') {
    return clean
  }
  const ext = getFileExtension(name)
  const map: Record<string, string> = {
    png: 'image/png',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    jfif: 'image/jpeg',
    gif: 'image/gif',
    webp: 'image/webp',
    svg: 'image/svg+xml',
    bmp: 'image/bmp',
    ico: 'image/x-icon',
    avif: 'image/avif',
    pdf: 'application/pdf',
    mp3: 'audio/mpeg',
    wav: 'audio/wav',
    ogg: 'audio/ogg',
    flac: 'audio/flac',
    m4a: 'audio/mp4',
    mp4: 'video/mp4',
    webm: 'video/webm',
    mov: 'video/quicktime',
    zip: 'application/zip',
    docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    pptx: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
    doc: 'application/msword',
    xls: 'application/vnd.ms-excel',
    ppt: 'application/vnd.ms-powerpoint',
    odt: 'application/vnd.oasis.opendocument.text',
    ods: 'application/vnd.oasis.opendocument.spreadsheet',
    odp: 'application/vnd.oasis.opendocument.presentation',
    md: 'text/markdown',
    markdown: 'text/markdown',
    txt: 'text/plain',
    json: 'application/json',
    yaml: 'application/yaml',
    yml: 'application/yaml',
    csv: 'text/csv',
    html: 'text/html',
    css: 'text/css',
    kform: 'application/vnd.kanri.form+json',
    kbase: 'application/vnd.kanri.bitable+json',
    ksheet: 'application/vnd.kanri.sheet+json',
    kboard: 'application/vnd.kanri.whiteboard+json',
    kmind: 'application/vnd.kanri.mindnote+json',
  }
  return map[ext] ?? 'application/octet-stream'
}

export function isThumbnailCandidate(node: SpaceNodeExtended): boolean {
  if (node.kind !== 'file' || node.traverseOnly) return false
  if (node.effectiveCapabilities && !hasCapability(node.effectiveCapabilities, 'preview')) {
    return false
  }
  const ext = getFileExtension(node.name)
  if (UNRENDERABLE_IMAGE_EXTS.has(ext)) return false
  const mime = (node.mimeType ?? '').toLowerCase()
  if (
    node.previewKind === 'image' ||
    node.previewKind === 'pdf' ||
    node.previewKind === 'office'
  ) {
    return true
  }
  if (mime.startsWith('image/') || mime === 'application/pdf') return true
  return [
    'png',
    'jpg',
    'jpeg',
    'gif',
    'webp',
    'avif',
    'bmp',
    'svg',
    'pdf',
    'doc',
    'docx',
    'xls',
    'xlsx',
    'ppt',
    'pptx',
    'odt',
    'ods',
    'odp',
  ].includes(ext)
}

export function isDeleteProtectedStatus(status?: SpaceRetentionStatus | null): boolean {
  if (!status) return false
  return Boolean(
    status.isDeleteProtected ||
      status.legalHoldActive ||
      status.wormActive ||
      (status.legalHolds?.length ?? 0) > 0 ||
      (status.wormPolicies?.length ?? 0) > 0 ||
      (status.policies?.length ?? 0) > 0,
  )
}
