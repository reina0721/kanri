import { useLocation } from 'react-router'

export type AppMode = 'view' | 'edit' | 'settings' | 'dialog'

export function useAppMode(): AppMode {
  const { pathname, search } = useLocation()
  if (pathname.startsWith('/settings')) return 'settings'
  if (search.includes('mode=edit')) return 'edit'
  return 'view'
}
