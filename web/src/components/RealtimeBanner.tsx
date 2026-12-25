import { Button } from '@kanri/design-system/office'
import { useRealtimeStore } from '@/stores/realtime'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import { RefreshCw, ShieldAlert, Sparkles, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export function RealtimeBanner() {
  const { t } = useTranslation('kanri')
  const notice = useRealtimeStore((s) => s.notice)
  const dismissNotice = useRealtimeStore((s) => s.dismissNotice)
  const requestWorkspaceRefresh = useRealtimeStore((s) => s.requestWorkspaceRefresh)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const loadSpaces = useSpacesStore((s) => s.loadSpaces)
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)

  if (!notice) return null

  const handleRefresh = async () => {
    if (notice.kind === 'acl') {
      await loadSpaces()
    }
    if (activeSpaceId) {
      await reloadAllLoaded(activeSpaceId)
    }
    requestWorkspaceRefresh()
  }

  return (
    <div
      className="flex items-center justify-between gap-3 border-b bg-primary/8 px-4 py-2 text-xs text-foreground"
      role="status"
      data-testid="realtime-update-banner"
    >
      <div className="flex items-center gap-2 min-w-0">
        {notice.kind === 'acl' ? (
          <ShieldAlert className="size-4 shrink-0 text-amber-600" />
        ) : (
          <Sparkles className="size-4 shrink-0 text-primary" />
        )}
        <span className="truncate font-medium">
          {notice.kind === 'acl'
            ? t('realtime.aclUpdated')
            : notice.selfActor
              ? t('realtime.contentUpdatedSelf')
              : t('realtime.contentUpdated')}
        </span>
      </div>
      <div className="flex items-center gap-1.5 shrink-0">
        <Button
          type="button"
          size="sm"
          variant="secondary"
          className="h-7 gap-1 px-2.5 text-xs"
          onClick={() => void handleRefresh()}
          data-testid="realtime-refresh-btn"
        >
          <RefreshCw className="size-3" />
          {t('realtime.refreshNow')}
        </Button>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="h-7 w-7"
          onClick={dismissNotice}
          aria-label={t('common.close')}
        >
          <X className="size-3.5" />
        </Button>
      </div>
    </div>
  )
}
