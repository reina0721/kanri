// Stage content widths supported by the unified Wiki viewer shell.
// 'reading' (legacy alias: 'default') = comfortable prose measure (860px)
// 'wide' = spacious multi-format stage (1240px)
// 'full' = edge-to-edge theater stage (100%)
export const CONTENT_WIDTHS = ['reading', 'wide', 'full'] as const

export type ContentWidth = (typeof CONTENT_WIDTHS)[number]

export const DEFAULT_CONTENT_WIDTH: ContentWidth = 'reading'

export function isContentWidth(value: unknown): value is ContentWidth {
  return (
    typeof value === 'string' &&
    (CONTENT_WIDTHS as readonly string[]).includes(value)
  )
}

// Normalizes stored or frontmatter values; maps legacy 'default' to 'reading'.
export function toContentWidth(value: unknown): ContentWidth {
  if (value === 'default') return 'reading'
  return isContentWidth(value) ? value : DEFAULT_CONTENT_WIDTH
}

export function contentWidthMaxClass(width: ContentWidth): string {
  switch (width) {
    case 'full':
      return 'max-w-none'
    case 'wide':
      return 'max-w-[1240px]'
    default:
      return 'max-w-[860px]'
  }
}

export function nextContentWidth(current: ContentWidth): ContentWidth {
  if (current === 'reading') return 'wide'
  if (current === 'wide') return 'full'
  return 'reading'
}
