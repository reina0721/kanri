import { useSessionStore } from '@/stores/session'
import { Loader2 } from 'lucide-react'
import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'

export default function RequireAuth({ children }: { children: ReactNode }) {
  const initialized = useSessionStore((s) => s.initialized)
  const profile = useSessionStore((s) => s.profile)
  const location = useLocation()

  if (!initialized) {
    return (
      <div className="flex h-screen items-center justify-center">
        <Loader2 className="text-muted-foreground h-7 w-7 animate-spin" />
      </div>
    )
  }

  if (!profile) {
    const redirectTo = `${location.pathname}${location.search}${location.hash}`
    return <Navigate to="/login" state={{ redirectTo }} replace />
  }

  return <>{children}</>
}
