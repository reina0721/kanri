import { isImageFile } from '@/lib/capabilities'

export function attachmentMarkdown(name: string, mime: string, uri: string) {
  const label = name.replace(/[\\[\]]/g, '\\$&').replace(/[\r\n]+/g, ' ')
  const link = `[${label}](${uri})`
  return isImageFile(name, mime) ? `!${link}\n` : `\n\n${link}\n\n`
}
