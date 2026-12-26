import { PublicFormRespondentStage } from '@kanri/domain-forms-studio'
import { createFileRoute } from '@tanstack/react-router'

async function fetchPublicFormSSR(token: string) {
  const origin =
    typeof process !== 'undefined' && process.env?.KANRI_API_TARGET
      ? process.env.KANRI_API_TARGET.replace(/\/+$/, '')
      : ''
  if (!origin) {
    return { protected: false, title: 'Kanri Form', questions: [] as const }
  }
  try {
    const res = await fetch(`${origin}/api/v1/forms/public/${encodeURIComponent(token)}`, {
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      return { protected: true, title: 'Kanri Form', questions: [] as const }
    }
    const json = (await res.json()) as { data?: { title?: string; requiresPassword?: boolean; questions?: unknown[] } }
    const form = json.data
    if (!form || form.requiresPassword) {
      return { protected: true, title: 'Kanri Form', questions: [] as const }
    }
    return {
      protected: false,
      title: form.title ?? 'Kanri Form',
      questions: (form.questions ?? []) as readonly { questionId: string; type: 'short_text'; title: string }[],
    }
  } catch {
    return { protected: true, title: 'Kanri Form', questions: [] as const }
  }
}

export const Route = createFileRoute('/form/$token')({
  loader: ({ params }) => fetchPublicFormSSR(params.token),
  head: ({ loaderData }) => ({
    meta: [
      { title: loaderData?.protected ? 'Kanri Form' : (loaderData?.title ?? 'Kanri Form') },
      { property: 'og:title', content: loaderData?.protected ? 'Kanri Form' : (loaderData?.title ?? 'Kanri Form') },
      { property: 'og:type', content: 'website' },
    ],
  }),
  component: PublicFormRoute,
})

function PublicFormRoute() {
  const { token } = Route.useParams()
  const data = Route.useLoaderData()
  return <PublicFormRespondentStage shareToken={token} title={data.title} questions={data.questions} />
}
