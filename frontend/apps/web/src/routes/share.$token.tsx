import { CoverAtmosphereScope } from '@kanri/design-system'
import { createFileRoute } from '@tanstack/react-router'

async function fetchPublicShareSSR(token: string) {
  const origin =
    typeof process !== 'undefined' && process.env?.KANRI_API_TARGET
      ? process.env.KANRI_API_TARGET.replace(/\/+$/, '')
      : ''
  if (!origin) {
    return { sanitized: true, title: 'Kanri Shared Resource' }
  }
  try {
    const res = await fetch(`${origin}/api/v1/shares/${encodeURIComponent(token)}`, {
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      return { sanitized: true, title: 'Kanri Shared Resource' }
    }
    const json = (await res.json()) as { data?: { name?: string; requiresPassword?: boolean; requiresAuth?: boolean } }
    const info = json.data
    // Anti-leak SSR guard: never expose real document titles in <meta> when password/auth protected.
    if (!info || info.requiresPassword || info.requiresAuth) {
      return { sanitized: true, title: 'Kanri Shared Resource' }
    }
    return { sanitized: false, title: info.name ?? 'Kanri Shared Resource' }
  } catch {
    return { sanitized: true, title: 'Kanri Shared Resource' }
  }
}

export const Route = createFileRoute('/share/$token')({
  loader: ({ params }) => fetchPublicShareSSR(params.token),
  head: ({ loaderData }) => ({
    meta: [
      { title: loaderData?.sanitized ? 'Kanri Shared Resource' : (loaderData?.title ?? 'Kanri Shared Resource') },
      { property: 'og:title', content: loaderData?.sanitized ? 'Kanri Shared Resource' : (loaderData?.title ?? 'Kanri Shared Resource') },
    ],
  }),
  component: PublicShareRoute,
})

function PublicShareRoute() {
  const data = Route.useLoaderData()
  return (
    <CoverAtmosphereScope>
      <main data-testid="public-share-ssr-stage" data-sanitized={data.sanitized ? 'true' : 'false'} style={{ maxWidth: 820, margin: '48px auto', padding: 28 }}>
        <h1 style={{ fontSize: 28, fontWeight: 800, margin: 0 }}>{data.title}</h1>
      </main>
    </CoverAtmosphereScope>
  )
}
