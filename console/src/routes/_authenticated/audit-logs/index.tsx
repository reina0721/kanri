import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { AuditLogsPage, type AuditLogsTab } from '@/features/audit-logs'

export const Route = createFileRoute('/_authenticated/audit-logs/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): {
    tab?: AuditLogsTab
    actor?: string
    category?: string
    action?: string
    ip?: string
    correlationId?: string
  } => ({
    tab: search.tab === 'siem' ? 'siem' : search.tab === 'search' ? 'search' : undefined,
    actor: typeof search.actor === 'string' && search.actor.trim() ? search.actor.trim() : undefined,
    category:
      typeof search.category === 'string' && search.category.trim()
        ? search.category.trim()
        : undefined,
    action:
      typeof search.action === 'string' && search.action.trim() ? search.action.trim() : undefined,
    ip: typeof search.ip === 'string' && search.ip.trim() ? search.ip.trim() : undefined,
    correlationId:
      typeof search.correlationId === 'string' && search.correlationId.trim()
        ? search.correlationId.trim()
        : undefined,
  }),
  component: function AuditLogsRouteComponent() {
    const { tab, actor, category, action, ip, correlationId } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: AuditLogsTab) => {
        void navigate({
          search: (prev) => ({
            ...prev,
            tab: next === 'search' ? undefined : next,
          }),
          replace: true,
        })
      },
      [navigate],
    )
    return (
      <AuditLogsPage
        initialTab={tab ?? 'search'}
        initialActor={actor}
        initialCategory={category}
        initialAction={action}
        initialClientIp={ip}
        initialCorrelationId={correlationId}
        onTabChange={handleTabChange}
      />
    )
  },
})
