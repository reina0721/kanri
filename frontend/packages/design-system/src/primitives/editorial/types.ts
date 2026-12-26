export type RichDocumentBlockType =
  | 'heading'
  | 'paragraph'
  | 'code'
  | 'math_block'
  | 'quote'
  | 'list'
  | 'callout'
  | 'details'
  | 'table'
  | 'mermaid'
  | 'image'
  | 'embed'
  | 'attachment'
  | 'footnote_def'
  | 'paywall_divider'
  | 'divider'

export type RichDocumentCalloutKind = 'note' | 'tip' | 'important' | 'warning' | 'caution'
export type RichDocumentListKind = 'bullet' | 'ordered' | 'task'
export type RichDocumentTableAlignment = 'left' | 'center' | 'right' | ''

export type RichDocumentEmbedKind =
  | 'video'
  | 'moment'
  | 'article'
  | 'anthology'
  | 'collection'
  | 'poll'
  | 'debate'
  | 'form'
  | 'question'
  | 'answer'
  | 'visual_work'
  | 'entry'
  | 'circle'

export interface RichDocumentGalleryImage {
  readonly imageKey: string
  readonly alt?: string
  readonly caption?: string
  readonly width?: number
  readonly height?: number
  readonly blurHash?: string
}

export interface RichDocumentBlock {
  readonly id?: string
  readonly type: RichDocumentBlockType
  readonly level?: number
  readonly text?: string
  readonly title?: string
  readonly attribution?: string
  readonly language?: string
  readonly filename?: string
  readonly highlightLines?: string
  readonly listKind?: RichDocumentListKind
  readonly items?: readonly string[]
  readonly checked?: readonly boolean[]
  readonly calloutKind?: RichDocumentCalloutKind
  readonly spoiler?: boolean
  readonly headers?: readonly string[]
  readonly alignments?: readonly RichDocumentTableAlignment[]
  readonly rows?: readonly (readonly string[])[]
  readonly imageKey?: string
  readonly caption?: string
  readonly width?: number
  readonly height?: number
  readonly blurHash?: string
  readonly images?: readonly RichDocumentGalleryImage[]
  readonly embedKind?: RichDocumentEmbedKind
  readonly embedId?: string
  readonly startSeconds?: number
  readonly attachmentId?: string
  readonly footnoteId?: string
  readonly children?: readonly RichDocumentBlock[]
}

export interface RichDocumentTocItem {
  readonly id: string
  readonly blockId?: string
  readonly level: number
  readonly text: string
}

export interface RichDocumentEmbedCard {
  readonly kind: RichDocumentEmbedKind
  readonly id: string
  readonly title?: string
  readonly summary?: string
  readonly coverUrl?: string
  readonly authorUid?: number
  readonly authorName?: string
  readonly available: boolean
  readonly reason?: string
}

export interface RichDocumentAttachmentItem {
  readonly attachmentId: string
  readonly articleId?: string
  readonly assetKey?: string
  readonly filename: string
  readonly mimeType: string
  readonly sizeBytes: number
  readonly sha256: string
  readonly description?: string
  readonly sortOrder?: number
  readonly downloadCount: number
  readonly createdAt?: string
}

export type RichDocumentAccessGateKind =
  | 'followers_only'
  | 'circle_members_only'
  | 'sponsors_only'
  | 'vip_only'
  | 'paid'
  | 'password'

export interface RichDocumentAccessGate {
  readonly locked: boolean
  readonly gateKind: RichDocumentAccessGateKind
  readonly requiredTierId?: string
  readonly previewBlockCount: number
  readonly hiddenBlockCount: number
  readonly hiddenWordCount: number
  readonly hiddenAttachmentCount: number
}

export type ReaderFontSize = 'sm' | 'md' | 'lg'
export type ReaderLineHeight = 'compact' | 'relaxed' | 'airy'
export type ReaderMeasure = 'standard' | 'wide'

export interface ReaderTypographyPrefs {
  readonly fontSize: ReaderFontSize
  readonly lineHeight: ReaderLineHeight
  readonly measure: ReaderMeasure
}

export const DEFAULT_READER_TYPOGRAPHY_PREFS: ReaderTypographyPrefs = {
  fontSize: 'md',
  lineHeight: 'relaxed',
  measure: 'standard',
}

export interface RichSelectionActionPayload {
  readonly text: string
  readonly blockId?: string
}
