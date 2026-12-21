import { createFileRoute } from '@tanstack/react-router'
import { SignInPage } from '@/features/auth/sign-in'

export const Route = createFileRoute('/(auth)/sign-in')({
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => {
    const raw = typeof search.redirect === 'string' ? search.redirect.trim() : ''
    const safe = raw.startsWith('/') && !raw.startsWith('//') ? raw : undefined
    return { redirect: safe }
  },
  component: function SignInRoute() {
    const { redirect } = Route.useSearch()
    return <SignInPage redirectTo={redirect} />
  },
})
