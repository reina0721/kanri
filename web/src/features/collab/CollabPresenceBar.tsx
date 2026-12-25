import { TooltipWrapper } from '@/components/TooltipWrapper'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { resolveApiUrl } from '@/lib/api/client'
import * as collabAPI from '@/lib/api/collab'
import { mapApiError } from '@/lib/api/errors'
import type { CollabArchiveResult } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { Archive, Loader2, Radio, Users, WifiOff } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type {
  CollabPeerState,
  CollabStatusSnapshot,
  KanriYjsProvider,
} from './yjsProvider'

interface CollabPresenceBarProps {
  provider: KanriYjsProvider
  spaceId: string
  nodeId: string
  changeNote?: string
  onArchived?: (result: CollabArchiveResult) => void
}

export function CollabPresenceBar({
  provider,
  spaceId,
  nodeId,
  changeNote,
  onArchived,
}: CollabPresenceBarProps) {
  const { t } = useTranslation('kanri')
  const [statusSnap, setStatusSnap] = useState<CollabStatusSnapshot>(() =>
    provider.getStatus(),
  )
  const [peers, setPeers] = useState<CollabPeerState[]>(() => provider.getPeers())
  const [archiving, setArchiving] = useState(false)

  useEffect(() => {
    const unsubStatus = provider.subscribeStatus(setStatusSnap)
    const unsubPeers = provider.subscribePeers(setPeers)
    return () => {
      unsubStatus()
      unsubPeers()
    }
  }, [provider])

  const handleArchive = async () => {
    if (archiving) return
    setArchiving(true)
    try {
      const res = await collabAPI.archiveCollab(spaceId, nodeId, {
        changeNote: changeNote?.trim() || undefined,
      })
      toast.success(t('collab.archivedToast', { version: res.versionNo }))
      onArchived?.(res)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setArchiving(false)
    }
  }

  const isConnected = statusSnap.status === 'connected'
  const isReconnecting =
    statusSnap.status === 'connecting' || statusSnap.status === 'reconnecting'

  const statusLabel = isConnected
    ? statusSnap.synced
      ? t('collab.statusConnected')
      : t('collab.statusSyncing')
    : isReconnecting
      ? t('collab.statusReconnecting')
      : t('collab.statusOffline')

  return (
    <div
      data-testid="collab-presence-bar"
      className="flex flex-wrap items-center justify-between gap-2 border-b bg-primary/5 px-4 py-1.5 text-xs"
    >
      <div className="flex flex-wrap items-center gap-3">
        <span
          data-testid="collab-status-pill"
          className={cn(
            'inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-medium',
            isConnected
              ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
              : isReconnecting
                ? 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
                : 'bg-destructive/15 text-destructive',
          )}
        >
          {isConnected ? (
            <Radio className="size-3 animate-pulse" />
          ) : isReconnecting ? (
            <Loader2 className="size-3 animate-spin" />
          ) : (
            <WifiOff className="size-3" />
          )}
          <span>{statusLabel}</span>
        </span>

        {statusSnap.error && (
          <span className="text-[11px] text-destructive">{statusSnap.error}</span>
        )}

        <div className="flex items-center gap-1.5" data-testid="collab-peers-list">
          <Users className="size-3.5 text-muted-foreground" />
          <div className="flex -space-x-1.5">
            {peers.slice(0, 8).map((peer) => {
              const isSelf = peer.clientId === provider.doc.clientID
              const isFollowing = statusSnap.followingClientId === peer.clientId
              return (
                <TooltipWrapper
                  key={peer.clientId}
                  label={isSelf ? peer.name : `${peer.name}${isFollowing ? ' ★' : ''}`}
                >
                  <button
                    type="button"
                    disabled={isSelf}
                    onClick={() => provider.followPeer(isFollowing ? null : peer.clientId)}
                    className={cn(
                      'rounded-full transition-transform focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                      !isSelf && 'cursor-pointer hover:scale-110',
                      isFollowing && 'ring-2 ring-primary ring-offset-1',
                    )}
                    data-testid={`collab-peer-${peer.clientId}`}
                  >
                    <Avatar
                      className="h-6 w-6 border-2 bg-background"
                      style={{ borderColor: peer.color }}
                    >
                      {peer.avatar && (
                        <AvatarImage src={resolveApiUrl(peer.avatar)} alt={peer.name} />
                      )}
                      <AvatarFallback
                        className="text-[10px] font-semibold text-white"
                        style={{ backgroundColor: peer.color }}
                      >
                        {peer.name[0]?.toUpperCase() || '?'}
                      </AvatarFallback>
                    </Avatar>
                  </button>
                </TooltipWrapper>
              )
            })}
          </div>
          <span className="text-[11px] text-muted-foreground">
            {t('collab.onlineCount', { count: Math.max(1, peers.length) })}
          </span>
        </div>
      </div>

      {!statusSnap.readOnly && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 gap-1.5 bg-background text-xs"
          disabled={archiving || !statusSnap.synced}
          onClick={() => void handleArchive()}
          data-testid="collab-archive-btn"
        >
          {archiving ? (
            <Loader2 className="size-3 animate-spin" />
          ) : (
            <Archive className="size-3" />
          )}
          <span>{t('collab.archiveVersionBtn')}</span>
        </Button>
      )}
    </div>
  )
}
