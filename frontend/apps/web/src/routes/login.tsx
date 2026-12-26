import { AuthSignInView } from '@kanri/domain-auth-settings'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/login')({
  component: LoginRoute,
})

function LoginRoute() {
  return <AuthSignInView />
}
