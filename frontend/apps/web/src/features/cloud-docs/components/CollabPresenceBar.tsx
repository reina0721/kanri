'use client'

import { Archive, Loader2, Lock, Radio, ShieldAlert, Users, WifiOff } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { mapApiError, resolveApiUrl } from '@/lib/api'
import { cn } from '@/lib/utils'
import { archiveCollab, type CollabArchiveResult } from '../api'
import type { CollabPeerState, CollabStatusSnapshot, KanriYjsProvider } from '../utils/yjsProvider'

export interface CollabPresenceBarProps {
  provider: KanriYjsProvider
  spaceId: string
  nodeId: string
  changeNote?: string
  onlyShowOnAlert?: boolean
  onArchived?: (result: CollabArchiveResult) => void
}

export function CollabTopbarStatus({ provider }: { provider: KanriYjsProvider }) {
  const { t } = useTranslation('kanri')
  const [statusSnap, setStatusSnap] = useState<CollabStatusSnapshot>(() => provider.getStatus())
  const [peers, setPeers] = useState<CollabPeerState[]>(() => provider.getPeers())

  useEffect(() => {
    const unsubStatus = provider.subscribeStatus(setStatusSnap)
    const unsubPeers = provider.subscribePeers(setPeers)
    return () => {
      unsubStatus()
      unsubPeers()
    }
  }, [provider])

  const isConnected = statusSnap.status === 'connected'
  const isReconnecting =
    statusSnap.status === 'connecting' || statusSnap.status === 'reconnecting'
  const dotClass = statusSnap.revoked
    ? 'bg-destructive'
    : isConnected
      ? 'bg-emerald-500 animate-pulse'
      : isReconnecting
        ? 'bg-amber-500 animate-pulse'
        : 'bg-destructive'

  return (
    <div
      className="inline-flex items-center gap-1.5 rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-[11px]"
      data-testid="cloud-doc-collab-topbar-status"
    >
      <span className={cn('size-2 shrink-0 rounded-full', dotClass)} />
      <div className="flex -space-x-1.5">
        {peers.slice(0, 4).map((peer) => {
          const isSelf = peer.clientId === provider.doc.clientID
          const isFollowing = statusSnap.followingClientId === peer.clientId
          return (
            <button
              key={peer.clientId}
              type="button"
              disabled={isSelf}
              onClick={() => provider.followPeer(isFollowing ? null : peer.clientId)}
              title={
                isSelf
                  ? peer.name
                  : isFollowing
                    ? t('cloudDocs.collab.followingPeer', { name: peer.name })
                    : t('cloudDocs.collab.followPeer', { name: peer.name })
              }
              className={cn(
                'rounded-full ring-1 ring-background transition-transform',
                !isSelf && 'hover:z-10 hover:scale-110 cursor-pointer',
                isFollowing && 'ring-primary',
              )}
              style={{ boxShadow: `0 0 0 1.5px ${peer.color}` }}
            >
              <Avatar className="size-4">
                {peer.avatar && <AvatarImage src={resolveApiUrl(peer.avatar)} alt={peer.name} />}
                <AvatarFallback
                  className="text-[8px] font-semibold text-white"
                  style={{ backgroundColor: peer.color }}
                >
                  {peer.name[0]?.toUpperCase() || '?'}
                </AvatarFallback>
              </Avatar>
            </button>
          )
        })}
      </div>
      <span className="tabular-nums text-muted-foreground">
        {t('cloudDocs.collab.peersOnline', { count: Math.max(1, peers.length) })}
      </span>
    </div>
  )
}

export function CollabPresenceBar({
  provider,
  spaceId,
  nodeId,
  changeNote,
  onlyShowOnAlert = false,
  onArchived,
}: CollabPresenceBarProps) {
  const { t } = useTranslation('kanri')
  const [statusSnap, setStatusSnap] = useState<CollabStatusSnapshot>(() => provider.getStatus())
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
      const res = await archiveCollab(spaceId, nodeId, {
        changeNote: changeNote?.trim() || undefined,
      })
      toast.success(t('cloudDocs.collab.archivedToast', { version: res.versionNo }))
      onArchived?.(res)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setArchiving(false)
    }
  }

  const isConnected = statusSnap.status === 'connected'
  const isReconnecting =
    statusSnap.status === 'connecting' || statusSnap.status === 'reconnecting'
  const isRevoked = statusSnap.revoked
  const isReadOnlyConnected = isConnected && statusSnap.synced && statusSnap.readOnly && !isRevoked

  if (
    onlyShowOnAlert &&
    !isRevoked &&
    !isReadOnlyConnected &&
    !statusSnap.error &&
    (isConnected || isReconnecting)
  ) {
    return null
  }

  const statusLabel = isRevoked
    ? t('cloudDocs.collab.statusRevoked')
    : isReadOnlyConnected
      ? t('cloudDocs.collab.statusReadOnly')
      : isConnected
        ? statusSnap.synced
          ? t('cloudDocs.collab.statusConnected')
          : t('cloudDocs.collab.statusSyncing')
        : isReconnecting
          ? t('cloudDocs.collab.statusReconnecting')
          : t('cloudDocs.collab.statusOffline')

  return (
    <div
      data-testid="cloud-doc-collab-bar"
      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/20 bg-primary/[0.04] px-3.5 py-2 text-xs print:hidden"
    >
      <div className="flex flex-wrap items-center gap-3">
        <span
          className={cn(
            'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium',
            isRevoked
              ? 'bg-destructive/15 text-destructive'
              : isReadOnlyConnected
                ? 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
                : isConnected
                  ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                  : isReconnecting
                    ? 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
                    : 'bg-destructive/15 text-destructive',
          )}
        >
          {isRevoked ? (
            <ShieldAlert className="size-3" />
          ) : isReadOnlyConnected ? (
            <Lock className="size-3" />
          ) : isConnected ? (
            <Radio className="size-3 animate-pulse" />
          ) : isReconnecting ? (
            <Loader2 className="size-3 animate-spin" />
          ) : (
            <WifiOff className="size-3" />
          )}
          <span>{statusLabel}</span>
        </span>

        {isReadOnlyConnected && (
          <span className="text-[11px] text-amber-800 dark:text-amber-300">
            {t('cloudDocs.collab.readOnlyNotice')}
          </span>
        )}
        {!isReadOnlyConnected && statusSnap.error && (
          <span className="text-[11px] text-destructive">{statusSnap.error}</span>
        )}

        <div className="flex items-center gap-2">
          <Users className="size-3.5 text-muted-foreground" />
          <div className="flex -space-x-1.5">
            {peers.slice(0, 8).map((peer) => {
              const isSelf = peer.clientId === provider.doc.clientID
              const isFollowing = statusSnap.followingClientId === peer.clientId
              return (
                <button
                  key={peer.clientId}
                  type="button"
                  disabled={isSelf}
                  onClick={() =>
                    provider.followPeer(isFollowing ? null : peer.clientId)
                  }
                  title={
                    isSelf
                      ? peer.name
                      : isFollowing
                        ? t('cloudDocs.collab.followingPeer', { name: peer.name })
                        : t('cloudDocs.collab.followPeer', { name: peer.name })
                  }
                  className={cn(
                    'rounded-full ring-2 ring-background transition-transform',
                    !isSelf && 'hover:z-10 hover:scale-110',
                    isFollowing && 'ring-primary',
                  )}
                  style={{ boxShadow: `0 0 0 2px ${peer.color}` }}
                >
                  <Avatar className="size-6">
                    {peer.avatar && <AvatarImage src={resolveApiUrl(peer.avatar)} alt={peer.name} />}
                    <AvatarFallback
                      className="text-[10px] font-semibold text-white"
                      style={{ backgroundColor: peer.color }}
                    >
                      {peer.name[0]?.toUpperCase() || '?'}
                    </AvatarFallback>
                  </Avatar>
                </button>
              )
            })}
          </div>
          <span className="tabular-nums text-[11px] text-muted-foreground">
            {t('cloudDocs.collab.peersOnline', { count: Math.max(1, peers.length) })}
          </span>
        </div>
      </div>

      {!isRevoked && !statusSnap.readOnly && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={archiving || !isConnected}
          onClick={() => void handleArchive()}
          className="h-7 gap-1.5 bg-background text-xs"
        >
          {archiving ? (
            <Loader2 className="size-3.5 animate-spin" />
          ) : (
            <Archive className="size-3.5" />
          )}
          <span>{t('cloudDocs.collab.archiveVersion')}</span>
        </Button>
      )}
    </div>
  )
}
