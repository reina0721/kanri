import { createFileRoute } from '@tanstack/react-router'
import { sanitizeConsoleRedirect } from '@/lib/auth-redirect'
import { SignInPage } from '@/features/auth/sign-in'

export const Route = createFileRoute('/(auth)/sign-in')({
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => {
    return { redirect: sanitizeConsoleRedirect(search.redirect) }
  },
  component: function SignInRoute() {
    const { redirect } = Route.useSearch()
    return <SignInPage redirectTo={redirect} />
  },
})
