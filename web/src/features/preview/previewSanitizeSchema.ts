import { KANRI_NODE_PROTOCOL } from '@/lib/nodeUri'
import { defaultSchema } from 'rehype-sanitize'

// Sanitizer schema for rendered markdown: the default GitHub schema plus
// workspace node media protocols, media tags and heading/line attributes.
// Only MarkdownPreview passes it to rehype-sanitize. Never mutate it: its nested
// arrays are shared with rehype-sanitize's defaultSchema.
export const previewSanitizeSchema = {
  ...defaultSchema,
  clobberPrefix: '',
  protocols: {
    ...defaultSchema.protocols,
    href: [
      ...(defaultSchema.protocols?.href ?? []),
      KANRI_NODE_PROTOCOL,
      'wikilink-notfound',
      'wikilink-ambiguous',
    ],
    src: [...(defaultSchema.protocols?.src ?? []), 'http', 'https', KANRI_NODE_PROTOCOL],
  },
  tagNames: [...(defaultSchema.tagNames || []), 'audio', 'video', 'mark'],
  attributes: {
    ...defaultSchema.attributes,
    '*': [
      ...(defaultSchema.attributes?.['*'] || []).filter(
        (attribute) => attribute !== 'name',
      ),
      'class',
      'className',
      'data-kanri-generated-id',
      'data-line',
      'data-line-numbers',
      'style',
    ],
    a: [...(defaultSchema.attributes?.a || []), 'name'],
    input: [...(defaultSchema.attributes?.input || []), 'name'],
    code: [
      ...(defaultSchema.attributes?.code || []),
      'className',
      'class',
      'data-line',
      'data-line-numbers',
    ],
    details: [...(defaultSchema.attributes?.details || []), 'name'],
    audio: [...(defaultSchema.attributes?.audio || []), 'controls', 'src'],
    video: [
      ...(defaultSchema.attributes?.video || []),
      'controls',
      'src',
      'preload',
    ],
  },
}
