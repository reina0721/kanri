import { createFileRoute } from '@tanstack/react-router'
import { SystemOpsPage } from '@/features/system'

export const Route = createFileRoute('/_authenticated/system/')({
  validateSearch: (search): { namespace?: string } => ({
    namespace: typeof search.namespace === 'string' && /^[a-z][a-z0-9_.-]*$/.test(search.namespace)
      ? search.namespace
      : undefined,
  }),
  component: SystemOpsPage,
})
