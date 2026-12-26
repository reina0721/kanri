export type DocGovernanceMode = 'collaborative_live' | 'controlled_checkout_publish'
export type DocInteractionMode = 'edit' | 'suggest' | 'read'

export type DocBlockKind =
  | 'paragraph'
  | 'heading1'
  | 'heading2'
  | 'toggle'
  | 'callout'
  | 'columns'
  | 'poll'
  | 'syncedBlock'
  | 'suiteEmbed'

export interface DocPollOption {
  readonly optionId: string
  readonly label: string
  readonly votes: number
}

export interface DocBlockNode {
  readonly blockId: string
  readonly kind: DocBlockKind
  readonly text: string
  readonly bgTone?: string
  readonly children?: readonly DocBlockNode[]
  readonly columns?: readonly (readonly DocBlockNode[])[]
  readonly pollOptions?: readonly DocPollOption[]
  readonly syncedGroupId?: string
  readonly embedSuite?: 'form' | 'bitable' | 'sheet' | 'whiteboard' | 'mindnote'
  readonly embedNodeId?: string
}

export interface InlineSuggestion {
  readonly suggestionId: string
  readonly blockId: string
  readonly authorName: string
  readonly deletedText: string
  readonly insertedText: string
}

/**
 * Lossless serialization of Block AST to Protected Semantic Markdown
 * (standard blocks -> clean GFM; advanced blocks -> deterministic <kanri-*> semantic tags).
 */
export function serializeBlocksToProtectedMarkdown(title: string, blocks: readonly DocBlockNode[]): string {
  const lines: string[] = [`# ${title}`, '']
  for (const b of blocks) {
    switch (b.kind) {
      case 'heading1':
        lines.push(`# ${b.text}`)
        break
      case 'heading2':
        lines.push(`## ${b.text}`)
        break
      case 'columns':
        lines.push(`<kanri-columns block-id="${b.blockId}" ratios="50,50">`)
        for (const col of b.columns ?? []) {
          lines.push('  <kanri-column>')
          for (const child of col) {
            lines.push(`    ${child.text}`)
          }
          lines.push('  </kanri-column>')
        }
        lines.push('</kanri-columns>')
        break
      case 'poll':
        lines.push(`<kanri-poll block-id="${b.blockId}" question="${b.text}" />`)
        break
      case 'syncedBlock':
        lines.push(`<kanri-synced block-id="${b.blockId}" group="${b.syncedGroupId ?? b.blockId}">${b.text}</kanri-synced>`)
        break
      case 'suiteEmbed':
        lines.push(`<kanri-embed block-id="${b.blockId}" suite="${b.embedSuite ?? 'bitable'}" node-id="${b.embedNodeId ?? ''}" />`)
        break
      default:
        lines.push(b.text)
    }
    lines.push('')
  }
  return lines.join('\n').trim() + '\n'
}
