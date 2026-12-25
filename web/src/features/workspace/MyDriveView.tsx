import { Button } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import { getPersonalSpace } from '@/lib/api/spaces'
import type { Space } from '@kanri/contracts-sdk'
import { useSpacesStore } from '@/stores/spaces'
import { FolderClosed, Loader2, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FolderView } from './FolderView'

export function MyDriveView() {
  const { t } = useTranslation('kanri')
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const [space, setSpace] = useState<Space | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const loadPersonal = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const sp = await getPersonalSpace()
      setSpace(sp)
      setActiveSpaceId(sp.spaceId)
    } catch (err) {
      setError(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [setActiveSpaceId, t])

  useEffect(() => {
    void loadPersonal()
  }, [loadPersonal])

  if (loading) {
    return (
      <div className="flex min-h-[45vh] items-center justify-center text-muted-foreground" data-testid="my-drive-loading">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (error || !space) {
    return (
      <div className="mx-auto flex max-w-md flex-col items-center justify-center gap-3 py-20 text-center" data-testid="my-drive-error">
        <FolderClosed className="size-10 text-muted-foreground/50" />
        <p className="text-sm font-medium">{error || t('common.unknownError')}</p>
        <Button type="button" variant="outline" size="sm" onClick={() => void loadPersonal()} className="gap-1.5">
          <RefreshCw className="size-3.5" />
          {t('common.refresh')}
        </Button>
      </div>
    )
  }

  return (
    <div data-testid="my-drive-view">
      <FolderView space={space} folder={null} breadcrumbs={[]} />
    </div>
  )
}
