import copy from 'copy-to-clipboard'

/**
 * Copies plain text using the async Clipboard API in secure contexts, falling back
 * to the copy-to-clipboard library on plain HTTP or restricted environments.
 * Returns true only when a copy path succeeded.
 */
export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) return false
  if (
    typeof navigator !== 'undefined' &&
    typeof navigator.clipboard?.writeText === 'function'
  ) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Fall back to copy-to-clipboard when clipboard permission or focus checks reject.
    }
  }
  try {
    return copy(text, { format: 'text/plain' })
  } catch {
    return false
  }
}
