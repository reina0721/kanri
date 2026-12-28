'use client'

import { useState, type FormEvent } from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Copy,
  Download,
  HardDrive,
  KeyRound,
  Laptop,
  Loader2,
  LogOut,
  Plus,
  ShieldCheck,
  Smartphone,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { useBootstrap } from '@/providers/AppProviders'
import { authAPI, mapApiError, type ActiveSession } from '@/lib/api'
import { copyTextToClipboard, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

export function SessionsTab() {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { logout } = useBootstrap()
  const [loggingOutAll, setLoggingOutAll] = useState(false)

  const sessionsQuery = useQuery({
    queryKey: ['me', 'sessions'],
    queryFn: () => authAPI.listMySessions(),
  })

  const handleToggleTrust = async (sess: ActiveSession) => {
    try {
      const res = sess.trusted
        ? await authAPI.untrustSession(sess.sessionId)
        : await authAPI.trustSession(sess.sessionId)
      await queryClient.invalidateQueries({ queryKey: ['me', 'sessions'] })
      toast.success(
        res.trusted ? t('settings.sessionTrustedToast') : t('settings.sessionUntrustedToast'),
      )
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleRevoke = async (sessionId: string) => {
    try {
      await authAPI.revokeMySession(sessionId)
      await queryClient.invalidateQueries({ queryKey: ['me', 'sessions'] })
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleLogoutOthers = async (keepCurrent: boolean) => {
    setLoggingOutAll(true)
    try {
      await authAPI.logoutAll(keepCurrent)
      if (!keepCurrent) {
        await logout()
        router.replace('/login')
        return
      }
      toast.success(t('settings.logoutAllSuccess'))
      await queryClient.invalidateQueries({ queryKey: ['me', 'sessions'] })
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setLoggingOutAll(false)
    }
  }

  const sessions = sessionsQuery.data ?? []

  return (
    <Card>
      <CardHeader className="flex-row flex-wrap items-center justify-between gap-2">
        <div>
          <CardTitle className="flex items-center gap-2">
            <Laptop className="size-4 text-primary" />
            <span>{t('settings.activeSessions')}</span>
          </CardTitle>
          <CardDescription>{t('settings.sessionsDesc')}</CardDescription>
        </div>
        <div className="flex gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={loggingOutAll}
            onClick={() => void handleLogoutOthers(true)}
          >
            <LogOut className="size-3.5" />
            <span>{t('settings.logoutAllButton')}</span>
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-2.5">
        {sessionsQuery.isLoading ? (
          <Loader2 className="size-4 animate-spin text-muted-foreground" />
        ) : sessions.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('common.empty')}</p>
        ) : (
          sessions.map((sess) => (
            <div
              key={sess.sessionId}
              className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-3 text-sm"
            >
              <div className="min-w-0 flex-1 space-y-0.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="truncate font-medium">
                    {sess.userAgent || sess.platform || sess.sessionId.slice(0, 12)}
                  </span>
                  {sess.current && <Badge variant="success">{t('settings.currentDevice')}</Badge>}
                  {sess.trusted && <Badge variant="secondary">{t('settings.trustedBadge')}</Badge>}
                </div>
                <p className="text-xs text-muted-foreground">
                  {sess.maskedIp || sess.ipAddress || '—'} · {formatRelativeTime(sess.lastSeenAt || sess.createdAt, i18n.language)}
                </p>
              </div>
              <div className="flex items-center gap-1.5">
                <Button variant="outline" size="sm" onClick={() => void handleToggleTrust(sess)}>
                  <ShieldCheck className="size-3.5" />
                  <span>{sess.trusted ? t('settings.untrustDevice') : t('settings.trustDevice')}</span>
                </Button>
                {!sess.current && (
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('settings.revokeSession')}
                    onClick={() => void handleRevoke(sess.sessionId)}
                  >
                    <Trash2 className="size-4 text-destructive" />
                  </Button>
                )}
              </div>
            </div>
          ))
        )}
      </CardContent>
    </Card>
  )
}

export function TokensTab() {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()

  const patsQuery = useQuery({
    queryKey: ['me', 'pats'],
    queryFn: () => authAPI.listMyPATs(),
    enabled: Boolean(siteConfig.pats.enabled),
  })

  const scopesQuery = useQuery({
    queryKey: ['pats', 'scopes'],
    queryFn: ({ signal }) => authAPI.listPATScopes(signal),
    enabled: Boolean(siteConfig.pats.enabled),
  })

  const [createOpen, setCreateOpen] = useState(false)
  const [name, setName] = useState('')
  const [expiresInDays, setExpiresInDays] = useState(30)
  const [selectedScopes, setSelectedScopes] = useState<string[]>([])
  const [creating, setCreating] = useState(false)
  const [revealedToken, setRevealedToken] = useState<string | null>(null)

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim() || selectedScopes.length === 0) return
    setCreating(true)
    try {
      const res = await authAPI.createMyPAT({
        name: name.trim(),
        scopes: selectedScopes,
        expiresInDays: expiresInDays > 0 ? expiresInDays : undefined,
      })
      setRevealedToken(res.token)
      setName('')
      setSelectedScopes([])
      setCreateOpen(false)
      await queryClient.invalidateQueries({ queryKey: ['me', 'pats'] })
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setCreating(false)
    }
  }

  const handleRevoke = async (tokenId: string) => {
    try {
      await authAPI.revokeMyPAT(tokenId)
      await queryClient.invalidateQueries({ queryKey: ['me', 'pats'] })
      toast.success(t('common.delete'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  if (!siteConfig.pats.enabled) {
    return (
      <Card>
        <CardContent className="py-10 text-center text-sm text-muted-foreground">
          {t('settings.patDisabled')}
        </CardContent>
      </Card>
    )
  }

  return (
    <div className="space-y-4">
      {revealedToken && (
        <Card className="border-emerald-500/40 bg-emerald-500/5">
          <CardHeader>
            <CardTitle className="text-sm text-emerald-700 dark:text-emerald-300">
              {t('settings.patTokenOnce')}
            </CardTitle>
          </CardHeader>
          <CardContent className="flex items-center gap-2">
            <code className="flex-1 overflow-x-auto rounded-lg border bg-background px-3 py-2 font-mono text-xs">
              {revealedToken}
            </code>
            <Button
              size="sm"
              onClick={() => {
                copyTextToClipboard(revealedToken)
                toast.success(t('common.copied'))
              }}
            >
              <Copy className="size-3.5" />
              <span>{t('common.copy')}</span>
            </Button>
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader className="flex-row items-center justify-between">
          <div>
            <CardTitle className="flex items-center gap-2">
              <KeyRound className="size-4 text-primary" />
              <span>{t('settings.tokensTab')}</span>
            </CardTitle>
            <CardDescription>
              {siteConfig.pats.maxTokensPerUser > 0
                ? t('settings.patLimitHint', {
                    maxPerUser: siteConfig.pats.maxTokensPerUser,
                    maxDays: siteConfig.pats.maxExpiryDays || 365,
                  })
                : t('settings.patsDesc')}
            </CardDescription>
          </div>
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="size-3.5" />
            <span>{t('settings.patCreate')}</span>
          </Button>
        </CardHeader>
        <CardContent className="space-y-2.5">
          {patsQuery.isLoading ? (
            <Loader2 className="size-4 animate-spin text-muted-foreground" />
          ) : (patsQuery.data ?? []).length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('common.empty')}</p>
          ) : (
            (patsQuery.data ?? []).map((tok) => (
              <div
                key={tok.tokenId}
                className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-3 text-sm"
              >
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2">
                    <span className="font-medium">{tok.name}</span>
                    {tok.prefix && (
                      <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
                        {tok.prefix}…
                      </code>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {(tok.scopes ?? []).map((sc) => (
                      <Badge key={sc} variant="secondary" className="text-[10px]">
                        {sc}
                      </Badge>
                    ))}
                  </div>
                  <p className="text-[11px] text-muted-foreground">
                    {formatDateTime(tok.createdAt, i18n.language)}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('settings.patRevoke')}
                  onClick={() => void handleRevoke(tok.tokenId)}
                >
                  <Trash2 className="size-4 text-destructive" />
                </Button>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('settings.patCreate')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreate(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label>{t('settings.patNameLabel')}</Label>
              <Input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('settings.patNamePlaceholder')}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t('settings.patExpiresLabel')}</Label>
              <Input
                type="number"
                min={1}
                max={siteConfig.pats.maxExpiryDays || 365}
                value={expiresInDays}
                onChange={(e) => setExpiresInDays(Number(e.target.value))}
              />
            </div>
            <div className="space-y-2">
              <Label>{t('settings.patScopesLabel')}</Label>
              <div className="max-h-48 space-y-1.5 overflow-y-auto rounded-lg border p-2.5">
                {(scopesQuery.data ?? []).map((sc) => {
                  const checked = selectedScopes.includes(sc.scope)
                  return (
                    <label
                      key={sc.scope}
                      className="flex cursor-pointer items-start gap-2 rounded p-1 text-xs hover:bg-muted/50"
                    >
                      <Checkbox
                        checked={checked}
                        onCheckedChange={(v) =>
                          setSelectedScopes((prev) =>
                            v ? [...prev, sc.scope] : prev.filter((s) => s !== sc.scope),
                          )
                        }
                      />
                      <div>
                        <p className="font-mono font-medium">{sc.scope}</p>
                        {sc.description && (
                          <p className="text-muted-foreground">{sc.description}</p>
                        )}
                      </div>
                    </label>
                  )
                })}
              </div>
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating || selectedScopes.length === 0}>
                {creating && <Loader2 className="size-4 animate-spin" />}
                {t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

export function SyncClientsTab() {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()

  const clientsQuery = useQuery({
    queryKey: ['sync', 'clients'],
    queryFn: () => authAPI.listMySyncClients(),
  })

  const offlineQuery = useQuery({
    queryKey: ['sync', 'offline-sessions'],
    queryFn: () => authAPI.listMyOfflineSessions(),
  })

  const downloadUrl =
    typeof siteConfig.sync.desktopDownloadUrl === 'string' && siteConfig.sync.desktopDownloadUrl
      ? siteConfig.sync.desktopDownloadUrl
      : '/api/v1/sync/desktop/update-feed'

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader className="flex-row flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="flex items-center gap-2">
              <HardDrive className="size-4 text-primary" />
              <span>{t('settings.devicesTab')}</span>
            </CardTitle>
            <CardDescription>{t('settings.devicesHint')}</CardDescription>
          </div>
          <Button variant="outline" size="sm" asChild>
            <a href={downloadUrl} target="_blank" rel="noopener noreferrer">
              <Download className="size-3.5" />
              <span>{t('settings.devicesDownloadBtn')}</span>
            </a>
          </Button>
        </CardHeader>
        <CardContent className="space-y-2.5">
          {clientsQuery.isLoading ? (
            <Loader2 className="size-4 animate-spin text-muted-foreground" />
          ) : (clientsQuery.data ?? []).length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('settings.devicesEmpty')}</p>
          ) : (
            (clientsQuery.data ?? []).map((cl) => (
              <div
                key={cl.clientId}
                className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-3 text-sm"
              >
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2">
                    <span className="font-medium">
                      {cl.deviceName || cl.name || cl.clientId.slice(0, 12)}
                    </span>
                    {cl.platform && <Badge variant="secondary">{cl.platform}</Badge>}
                    {cl.appVersion && <Badge variant="outline">v{cl.appVersion}</Badge>}
                  </div>
                  {(cl.mountedSpaces?.length ?? 0) > 0 && (
                    <div className="flex flex-wrap gap-1">
                      {cl.mountedSpaces?.map((sp) => (
                        <Badge key={sp.spaceId} variant="secondary" className="text-[10px]">
                          {sp.spaceName || sp.spaceId}
                        </Badge>
                      ))}
                    </div>
                  )}
                  <p className="text-[11px] text-muted-foreground">
                    {formatDateTime(cl.lastSeenAt || cl.createdAt, i18n.language)}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('settings.devicesRevoke')}
                  onClick={() =>
                    void authAPI
                      .revokeMySyncClient(cl.clientId)
                      .then(() => queryClient.invalidateQueries({ queryKey: ['sync', 'clients'] }))
                      .catch((err) => toast.error(mapApiError(err).message))
                  }
                >
                  <Trash2 className="size-4 text-destructive" />
                </Button>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Smartphone className="size-4 text-primary" />
            <span>{t('settings.offlineLeasesTitle')}</span>
          </CardTitle>
          <CardDescription>{t('settings.offlineLeasesDesc')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-2">
          {(offlineQuery.data ?? []).length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('settings.offlineLeasesEmpty')}</p>
          ) : (
            (offlineQuery.data ?? []).map((sess) => (
              <div
                key={sess.sessionId}
                className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
              >
                <div>
                  <p className="font-medium">{sess.deviceLabel || sess.sessionId.slice(0, 12)}</p>
                  <p className="text-muted-foreground">
                    {formatDateTime(sess.lastHeartbeatAt || sess.createdAt, i18n.language)}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('settings.offlineRevoke')}
                  onClick={() =>
                    void authAPI
                      .revokeMyOfflineSession(sess.sessionId)
                      .then(() =>
                        queryClient.invalidateQueries({ queryKey: ['sync', 'offline-sessions'] }),
                      )
                      .catch((err) => toast.error(mapApiError(err).message))
                  }
                >
                  <Trash2 className="size-3.5 text-destructive" />
                </Button>
              </div>
            ))
          )}
        </CardContent>
      </Card>
    </div>
  )
}
