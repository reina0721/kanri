/**
 * Resolves the target URL for jumping from the Admin Console into the Kanri Web Workspace.
 *
 * Precedence:
 * 1. Deployment-injected `<meta name="kanri-web-url" content="...">`
 * 2. Runtime public site config `publicBaseUrl`
 * 3. Build-time `VITE_WEB_URL`
 * 4. Local development fallback (`<protocol>//<hostname>:5173`)
 */
export function resolveWebWorkspaceUrl(publicBaseUrl?: string | null): string {
  if (typeof document !== 'undefined') {
    const metaUrl = document
      .querySelector<HTMLMetaElement>('meta[name="kanri-web-url"]')
      ?.content?.trim()
    if (metaUrl) return metaUrl
  }

  const configured = publicBaseUrl?.trim()
  if (configured) return configured

  const envUrl = import.meta.env.VITE_WEB_URL?.trim()
  if (envUrl) return envUrl

  if (typeof window !== 'undefined') {
    return `${window.location.protocol}//${window.location.hostname}:5173`
  }

  return 'http://localhost:5173'
}
