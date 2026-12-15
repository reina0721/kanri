import { uploadAsset, type AttachmentDestination } from '@/lib/api/assets'
import { useSiteConfigStore } from '@/stores/siteConfig'
import pLimit from 'p-limit'

// Matches markdown image references whose source is an inline base64 data URI,
// e.g. from `![alt](data:image/png;base64,AAAA...)`.
const DATA_URI_IMAGE_RE =
  /!\[([^\]]*)\]\(data:([a-zA-Z0-9.+-]+\/[a-zA-Z0-9.+-]+);base64,([A-Za-z0-9+/=]+)\)/g

function estimateBase64DecodedSize(base64: string): number {
  const padding = base64.endsWith('==') ? 2 : base64.endsWith('=') ? 1 : 0
  return Math.floor((base64.length * 3) / 4) - padding
}

function dataUriToFile(mimeType: string, base64: string, name: string): File {
  const byteString = atob(base64)
  const bytes = new Uint8Array(byteString.length)
  for (let i = 0; i < byteString.length; i++) {
    bytes[i] = byteString.charCodeAt(i)
  }
  return new File([bytes], name, { type: mimeType })
}

export interface InlineImageUploadSummary {
  uploaded: number
  failed: number
}

/**
 * Rich-pasted HTML (Word/Outlook/web pages) can embed images as inline
 * base64 data URIs. Uploads each inline image concurrently via p-limit and
 * rewrites its reference; oversized or failed images gracefully degrade to alt text.
 */
export async function uploadInlineDataUriImages(
  markdown: string,
  destination: AttachmentDestination,
  maxAssetUploadSizeBytes: number,
  onSummary?: (summary: InlineImageUploadSummary) => void,
): Promise<string> {
  const matches = Array.from(markdown.matchAll(DATA_URI_IMAGE_RE))
  if (matches.length === 0) return markdown

  const portal = useSiteConfigStore.getState().config.portal
  const concurrency = Math.max(1, Math.min(portal.editorMaxConcurrentUploads ?? 3, 6))
  const limit = pLimit(concurrency)
  const stamp = Date.now()

  let uploaded = 0
  let failed = 0

  const replacements = await Promise.all(
    matches.map((match, idx) =>
      limit(async () => {
        const [fullMatch, alt, mimeType, base64] = match
        try {
          if (!mimeType.startsWith('image/')) {
            failed += 1
            return { fullMatch, replacement: alt }
          }
          if (estimateBase64DecodedSize(base64) > maxAssetUploadSizeBytes) {
            failed += 1
            return { fullMatch, replacement: alt }
          }
          const ext = mimeType.split('/')[1]?.split('+')[0] || 'png'
          const file = dataUriToFile(
            mimeType,
            base64,
            `pasted-image-${stamp}-${idx + 1}.${ext}`,
          )
          if (file.size > maxAssetUploadSizeBytes) {
            failed += 1
            return { fullMatch, replacement: alt }
          }
          const res = await uploadAsset(destination, file)
          uploaded += 1
          return { fullMatch, replacement: `![${alt}](${res.file})` }
        } catch {
          failed += 1
          return { fullMatch, replacement: alt }
        }
      }),
    ),
  )

  let result = markdown
  for (const { fullMatch, replacement } of replacements) {
    result = result.replace(fullMatch, replacement)
  }
  onSummary?.({ uploaded, failed })
  return result
}
