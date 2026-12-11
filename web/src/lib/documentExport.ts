function escapeHtml(text: string): string {
  return text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}

function stripExtension(filename: string): string {
  const idx = filename.lastIndexOf('.')
  return idx > 0 ? filename.slice(0, idx) : filename
}

export function triggerBlobDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

export function exportPureMarkdown(filename: string, content: string): void {
  const base = stripExtension(filename || 'document')
  const outName = filename.toLowerCase().endsWith('.md') ? filename : `${base}.md`
  const blob = new Blob([content], { type: 'text/markdown;charset=utf-8' })
  triggerBlobDownload(blob, outName)
}

const STANDALONE_HTML_STYLES = `
:root { color-scheme: light; }
* { box-sizing: border-box; }
body {
  margin: 0;
  padding: 2.5rem 1.5rem;
  font-family: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  line-height: 1.7;
  color: #111827;
  background: #ffffff;
}
main {
  max-width: 820px;
  margin: 0 auto;
}
h1, h2, h3, h4, h5, h6 {
  line-height: 1.3;
  font-weight: 650;
  margin-top: 1.75rem;
  margin-bottom: 0.75rem;
  color: #0f172a;
}
h1 { font-size: 2rem; border-bottom: 1px solid #e5e7eb; padding-bottom: 0.5rem; }
h2 { font-size: 1.5rem; border-bottom: 1px solid #f1f5f9; padding-bottom: 0.35rem; }
h3 { font-size: 1.25rem; }
p, ul, ol, blockquote, table, pre { margin-top: 0; margin-bottom: 1rem; }
a { color: #15803d; text-decoration: underline; }
code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 0.875em;
  background: #f1f5f9;
  padding: 0.15em 0.35em;
  border-radius: 4px;
}
pre {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 1rem;
  overflow-x: auto;
}
pre code { background: transparent; padding: 0; }
blockquote {
  margin-left: 0;
  padding: 0.5rem 1rem;
  border-left: 4px solid #cbd5e1;
  color: #475569;
  background: #f8fafc;
}
.markdown-shoutout {
  border-radius: 8px;
  padding: 0.85rem 1rem;
  margin-bottom: 1rem;
  border-left: 4px solid #15803d;
  background: #f0fdf4;
}
.markdown-shoutout__title { font-weight: 600; margin-bottom: 0.35rem; }
table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.92rem;
}
th, td {
  border: 1px solid #e2e8f0;
  padding: 0.5rem 0.75rem;
  text-align: left;
}
th { background: #f8fafc; font-weight: 600; }
img, svg { max-width: 100%; height: auto; }
@media print {
  body { padding: 0; }
}
`.trim()

function serializeElementBody(contentRoot: HTMLElement): string {
  const clone = contentRoot.cloneNode(true) as HTMLElement
  // Strip interactive chrome (copy buttons, headline anchor buttons, print-hidden chrome)
  clone
    .querySelectorAll('button, .print\\:hidden, [data-export-ignore="true"]')
    .forEach((el) => el.remove())

  const serializer = new XMLSerializer()
  const parts: string[] = []
  for (const child of Array.from(clone.childNodes)) {
    if (child.nodeType === Node.TEXT_NODE) {
      parts.push(escapeHtml(child.textContent ?? ''))
    } else if (child.nodeType === Node.ELEMENT_NODE) {
      parts.push(serializer.serializeToString(child))
    }
  }
  return parts.join('\n')
}

export function buildStandaloneHtml(
  title: string,
  contentRoot: HTMLElement | null,
  fallbackText = '',
): string {
  const safeTitle = escapeHtml(title || 'Document')
  const bodyHtml = contentRoot
    ? serializeElementBody(contentRoot)
    : `<pre>${escapeHtml(fallbackText)}</pre>`

  return `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>${safeTitle}</title>
  <style>
${STANDALONE_HTML_STYLES}
  </style>
</head>
<body>
  <main>
${bodyHtml}
  </main>
</body>
</html>
`
}

export function exportStandaloneHtml(
  filename: string,
  title: string,
  contentRoot: HTMLElement | null,
  fallbackText = '',
): void {
  const base = stripExtension(filename || 'document')
  const html = buildStandaloneHtml(title || base, contentRoot, fallbackText)
  const blob = new Blob([html], { type: 'text/html;charset=utf-8' })
  triggerBlobDownload(blob, `${base}.html`)
}

export function printDocument(): void {
  window.print()
}

export async function exportDocumentPdf(options?: {
  watermarkOnDownload?: boolean
  downloadServerPdf?: () => Promise<void>
}): Promise<void> {
  if (options?.watermarkOnDownload && options.downloadServerPdf) {
    await options.downloadServerPdf()
    return
  }
  window.print()
}
