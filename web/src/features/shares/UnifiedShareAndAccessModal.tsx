import { EmployeePicker } from '@/components/EmployeePicker'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import { ShareAttachmentPicker } from './ShareAttachmentPicker'
import * as aclAPI from '@/lib/api/acl'
import { resolveApiUrl } from '@/lib/api/client'
import { isConflictError, isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import * as sharesAPI from '@/lib/api/shares'
import type {
  ACLRule,
  AttachmentCandidate,
  Capability,
  DirectoryUserCard,
  ShareLink,
  SpaceNode,
} from '@kanri/contracts-sdk'
import { hasCapability, isMarkdownFile } from '@/lib/capabilities'
import { copyTextToClipboard } from '@/lib/clipboard'
import { BASE_PATH } from '@/lib/config'
import { formatDateTime } from '@/lib/dateLocale'
import { triggerBlobDownload } from '@/lib/documentExport'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useStepUpStore } from '@/stores/stepUp'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import {
  Check,
  Copy,
  Download,
  Eye,
  EyeOff,
  Link2,
  Loader2,
  Lock,
  QrCode,
  Share2,
  Shield,
  SlidersHorizontal,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface UnifiedShareAndAccessModalProps {
  open: boolean
  spaceId: string
  node: SpaceNode | null
  onClose: () => void
  onOpenAdvancedAcl?: () => void
}

type CollaboratorTier = 'viewer' | 'download' | 'editor' | 'manager'

const TIER_CAPS: Record<CollaboratorTier, Capability[]> = {
  viewer: ['browse', 'preview'],
  download: ['browse', 'preview', 'download'],
  editor: ['browse', 'preview', 'download', 'create', 'edit', 'rename_move', 'history_view'],
  manager: [
    'browse',
    'preview',
    'download',
    'create',
    'edit',
    'rename_move',
    'delete',
    'history_view',
    'history_restore',
    'sync_push',
    'share',
    'manage_acl',
  ],
}

function inferRuleTier(rule: ACLRule): CollaboratorTier {
  const caps = new Set(rule.capabilities ?? [])
  if (caps.has('manage_acl')) return 'manager'
  if (caps.has('edit') || caps.has('create')) return 'editor'
  if (caps.has('download')) return 'download'
  return 'viewer'
}

function publicShareUrl(baseUrl: string | undefined, sharePath: string): string {
  if (!baseUrl || !URL.canParse(baseUrl)) return ''
  const base = new URL(baseUrl)
  if (base.protocol !== 'http:' && base.protocol !== 'https:') return ''
  return base.origin + base.pathname.replace(/\/+$/, '') + sharePath
}

export function UnifiedShareAndAccessModal({
  open,
  spaceId,
  node,
  onClose,
  onOpenAdvancedAcl,
}: UnifiedShareAndAccessModalProps) {
  const { t, i18n } = useTranslation('kanri')
  const publicBaseUrl = useSiteConfigStore((s) => s.config.publicBaseUrl)
  const portalCfg = useSiteConfigStore((s) => s.config.portal)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const canManageAcl = node ? hasCapability(node.effectiveCapabilities, 'manage_acl') : false
  const canShare = node ? hasCapability(node.effectiveCapabilities, 'share') : true
  const canDownloadNode = node ? hasCapability(node.effectiveCapabilities, 'download') : true
  const allowPublicShares = portalCfg.allowPublicShares
  const defaultExpiryDays = portalCfg.shareDefaultExpiryDays

  const [activeTab, setActiveTab] = useState<'collaborators' | 'links'>(
    canManageAcl ? 'collaborators' : 'links',
  )
  const [copiedDocLink, setCopiedDocLink] = useState(false)

  // Collaborators (ACL quick-grant) state
  const [aclLoading, setAclLoading] = useState(false)
  const [rules, setRules] = useState<ACLRule[]>([])
  const [selectedUser, setSelectedUser] = useState<DirectoryUserCard | null>(null)
  const [tier, setTier] = useState<CollaboratorTier>('viewer')
  const [collabExpiryDays, setCollabExpiryDays] = useState('0')
  const [granting, setGranting] = useState(false)

  // Share links state
  const [mode, setMode] = useState<'preview_only' | 'preview_and_download'>('preview_only')
  const [accessScope, setAccessScope] = useState<'internal' | 'public'>('internal')
  const [expiryDays, setExpiryDays] = useState<string>(String(defaultExpiryDays))
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [maxViews, setMaxViews] = useState('0')
  const [creating, setCreating] = useState(false)
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [sessionTokens, setSessionTokens] = useState<Record<string, string>>({})
  const [selectedQrToken, setSelectedQrToken] = useState<string | null>(null)
  const qrContainerRef = useRef<HTMLDivElement>(null)
  const [links, setLinks] = useState<ShareLink[]>([])
  const [linksLoading, setLinksLoading] = useState(false)
  const [candidates, setCandidates] = useState<{ versionNo: number; items: AttachmentCandidate[] }>()
  const [selectedAttachments, setSelectedAttachments] = useState<string[]>([])
  const [candidateError, setCandidateError] = useState('')

  const canSelectAttachments = Boolean(
    node?.kind === 'file' &&
      isMarkdownFile(node.name, node.mimeType) &&
      portalCfg.allowShareAttachments,
  )

  const activeQrToken = selectedQrToken || createdToken
  const sharePath = createdToken ? '/share/' + encodeURIComponent(createdToken) : ''
  const currentUrl = window.location.origin + BASE_PATH + sharePath
  const deploymentUrl = document.querySelector<HTMLMetaElement>('meta[name="kanri-web-url"]')?.content
  const publicUrl = publicShareUrl(publicBaseUrl || deploymentUrl || '', sharePath)
  const qrSharePath = activeQrToken ? '/share/' + encodeURIComponent(activeQrToken) : ''
  const qrTargetUrl =
    publicShareUrl(publicBaseUrl || deploymentUrl || '', qrSharePath) ||
    window.location.origin + BASE_PATH + qrSharePath

  const loadCollaborators = useCallback(async () => {
    if (!open || !spaceId || !canManageAcl) return
    setAclLoading(true)
    try {
      const res = node
        ? await aclAPI.getNodeACL(spaceId, node.nodeId)
        : await aclAPI.getSpaceACL(spaceId)
      const list = (res.rules ?? []).filter((r) => r.effect === 'allow')
      setRules(list)
      void resolveIds(
        list.filter((r) => r.principalKind === 'user' && r.principalId).map((r) => r.principalId),
      )
    } catch {
      setRules([])
    } finally {
      setAclLoading(false)
    }
  }, [open, spaceId, node, canManageAcl, resolveIds])

  const loadShares = useCallback(async () => {
    if (!open || !spaceId || !canShare) return
    setLinksLoading(true)
    try {
      const list = await sharesAPI.listSpaceShares(spaceId, node?.nodeId)
      setLinks(node ? list.filter((l) => l.nodeId === node.nodeId) : list)
    } catch {
      setLinks([])
    } finally {
      setLinksLoading(false)
    }
  }, [open, spaceId, node, canShare])

  useEffect(() => {
    if (!open) return
    setActiveTab(canManageAcl ? 'collaborators' : 'links')
    setExpiryDays(String(defaultExpiryDays))
    setCreatedToken(null)
    setSelectedQrToken(null)
    setShowPassword(false)
    void loadCollaborators()
    void loadShares()
  }, [open, canManageAcl, defaultExpiryDays, loadCollaborators, loadShares])

  useEffect(() => {
    let active = true
    setCandidates(undefined)
    setSelectedAttachments([])
    setCandidateError('')
    if (open && node && canSelectAttachments) {
      sharesAPI
        .getShareAttachmentCandidates(spaceId, node.nodeId)
        .then((result) => {
          if (active) setCandidates(result)
        })
        .catch((err) => {
          if (active) setCandidateError(mapApiError(err).message)
        })
    }
    return () => {
      active = false
    }
  }, [open, node, spaceId, canSelectAttachments])

  const handleAddCollaborator = async () => {
    if (!selectedUser || granting) return
    setGranting(true)
    const runGrant = async () => {
      const days = Number(collabExpiryDays)
      const expiresAt =
        days > 0 ? new Date(Date.now() + days * 86400_000).toISOString() : undefined
      const payload: aclAPI.CreateACLRuleInput = {
        principalKind: 'user',
        principalId: selectedUser.accountId,
        effect: 'allow',
        capabilities: TIER_CAPS[tier],
        inheritToChildren: true,
        expiresAt,
      }
      if (node) {
        await aclAPI.createNodeACLRule(spaceId, node.nodeId, payload)
      } else {
        await aclAPI.createSpaceACLRule(spaceId, payload)
      }
    }
    try {
      try {
        await runGrant()
      } catch (err) {
        if (isStepUpRequiredError(err)) {
          const verified = await promptStepUp('acl_change', node?.nodeId || spaceId)
          if (verified) {
            await runGrant()
          } else {
            return
          }
        } else {
          throw err
        }
      }
      setSelectedUser(null)
      toast.success(t('share.collaboratorAdded'))
      await loadCollaborators()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setGranting(false)
    }
  }

  const handleRemoveRule = async (ruleId: string) => {
    try {
      await aclAPI.deleteACLRule(spaceId, ruleId)
      setRules((prev) => prev.filter((r) => r.ruleId !== ruleId))
      toast.success(t('share.collaboratorRemoved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleCreateLink = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!node || creating) return
    setCreating(true)
    try {
      const days = Number(expiryDays)
      const expiresAt =
        days > 0 ? new Date(Date.now() + days * 86400_000).toISOString() : undefined
      const created = await sharesAPI.createShareLink(spaceId, {
        nodeId: node.nodeId,
        ...(canSelectAttachments && candidates && selectedAttachments.length
          ? {
              attachmentNodeIds: selectedAttachments,
              documentVersionNo: candidates.versionNo,
            }
          : {}),
        mode: canDownloadNode ? mode : 'preview_only',
        accessScope: allowPublicShares ? accessScope : 'internal',
        password: password.trim() || undefined,
        expiresAt,
        maxViews: Number(maxViews) > 0 ? Number(maxViews) : undefined,
      })
      setCreatedToken(created.token || null)
      setSelectedQrToken(created.token || null)
      if (created.token && created.shareId) {
        setSessionTokens((prev) => ({ ...prev, [created.shareId]: created.token! }))
      }
      setPassword('')
      setSelectedAttachments([])
      await loadShares()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      if (isConflictError(err)) {
        void loadShares()
      }
    } finally {
      setCreating(false)
    }
  }

  const handleRevoke = async (shareId: string) => {
    try {
      await sharesAPI.revokeShareLink(spaceId, shareId)
      setLinks((prev) => prev.filter((l) => l.shareId !== shareId))
      toast.success(t('share.revoked'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleCopyDocLink = async () => {
    const path = node
      ? `${BASE_PATH}/s/${encodeURIComponent(spaceId)}/node/${encodeURIComponent(node.nodeId)}`
      : `${BASE_PATH}/s/${encodeURIComponent(spaceId)}`
    const ok = await copyTextToClipboard(`${window.location.origin}${path}`)
    if (ok) {
      setCopiedDocLink(true)
      toast.success(t('common.copied'))
      window.setTimeout(() => setCopiedDocLink(false), 1800)
    }
  }

  const copyText = async (txt: string) => {
    const ok = await copyTextToClipboard(txt)
    if (ok) toast.success(t('common.copied'))
    else toast.error(t('common.unknownError'))
  }

  const handleDownloadQrSvg = () => {
    const svg = qrContainerRef.current?.querySelector('svg')
    if (!svg) return
    const serialized = new XMLSerializer().serializeToString(svg)
    const blob = new Blob([serialized], { type: 'image/svg+xml;charset=utf-8' })
    const safeName = (node?.name || 'share').replace(/[^\w.-]+/g, '_')
    triggerBlobDownload(blob, `${safeName}-qr.svg`)
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-xl" data-testid="unified-share-modal">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-base">
            <Share2 className="size-4 text-primary" />
            <span className="truncate">
              {t('share.unifiedTitle')}
              {node ? ` · ${node.name}` : ''}
            </span>
          </DialogTitle>
        </DialogHeader>

        <Tabs
          value={activeTab}
          onValueChange={(v) => setActiveTab(v as 'collaborators' | 'links')}
          className="space-y-3"
        >
          <TabsList className="grid w-full grid-cols-2">
            <TabsTrigger value="collaborators" className="gap-1.5 text-xs">
              <Users className="size-3.5" />
              <span>{t('share.tabCollaborators')}</span>
            </TabsTrigger>
            <TabsTrigger value="links" className="gap-1.5 text-xs">
              <Link2 className="size-3.5" />
              <span>{t('share.tabLinkSharing')}</span>
            </TabsTrigger>
          </TabsList>

          <TabsContent value="collaborators" className="space-y-3.5">
            {canManageAcl ? (
              <>
                <div className="space-y-2.5 rounded-xl border border-border/70 bg-muted/30 p-3.5">
                  <Label className="text-xs font-medium">{t('share.inviteCollaboratorLabel')}</Label>
                  <EmployeePicker
                    value={selectedUser}
                    onChange={setSelectedUser}
                    placeholder={t('share.searchPeoplePlaceholder')}
                  />
                  <div className="flex flex-wrap items-center gap-2">
                    <select
                      value={tier}
                      onChange={(e) => setTier(e.target.value as CollaboratorTier)}
                      className="h-8 flex-1 rounded-lg border border-input bg-background px-2.5 text-xs"
                      aria-label={t('accessRequest.selectTierLabel')}
                    >
                      <option value="viewer">{t('accessRequest.tiers.viewer')}</option>
                      <option value="download">{t('accessRequest.tiers.download')}</option>
                      <option value="editor">{t('accessRequest.tiers.editor')}</option>
                      <option value="manager">{t('accessRequest.tiers.manager')}</option>
                    </select>
                    <select
                      value={collabExpiryDays}
                      onChange={(e) => setCollabExpiryDays(e.target.value)}
                      className="h-8 rounded-lg border border-input bg-background px-2.5 text-xs"
                      aria-label={t('share.expiryLabel')}
                    >
                      <option value="0">{t('share.expiryNever')}</option>
                      <option value="7">{t('share.expiry7d')}</option>
                      <option value="30">{t('share.expiry30d')}</option>
                    </select>
                    <Button
                      type="button"
                      size="sm"
                      disabled={!selectedUser || granting}
                      onClick={() => void handleAddCollaborator()}
                      className="h-8 gap-1.5"
                      data-testid="unified-share-add-collab-btn"
                    >
                      {granting ? (
                        <Loader2 className="size-3.5 animate-spin" />
                      ) : (
                        <UserPlus className="size-3.5" />
                      )}
                      <span>{t('share.addCollaboratorBtn')}</span>
                    </Button>
                  </div>
                </div>

                <div className="space-y-1.5">
                  <h4 className="text-xs font-medium text-muted-foreground">
                    {t('share.currentCollaborators')}
                  </h4>
                  {aclLoading ? (
                    <div className="flex justify-center py-5">
                      <Loader2 className="size-4 animate-spin text-muted-foreground" />
                    </div>
                  ) : rules.length === 0 ? (
                    <p className="rounded-lg border border-dashed py-4 text-center text-xs text-muted-foreground">
                      {t('share.noDirectCollaborators')}
                    </p>
                  ) : (
                    <div className="max-h-52 space-y-1.5 overflow-y-auto custom-scrollbar">
                      {rules.map((rule) => {
                        const userCard =
                          rule.principalKind === 'user' && rule.principalId
                            ? usersById[rule.principalId]
                            : undefined
                        const displayName =
                          rule.principalKind === 'all_users'
                            ? t('acl.principalAuthenticated')
                            : userCard?.nickname ||
                              userCard?.username ||
                              rule.principalId ||
                              rule.principalKind
                        const ruleTier = inferRuleTier(rule)
                        return (
                          <div
                            key={rule.ruleId}
                            className="flex items-center justify-between gap-2 rounded-lg border border-border/60 bg-card px-3 py-2 text-xs"
                          >
                            <div className="flex min-w-0 items-center gap-2.5">
                              <Avatar className="size-7 shrink-0">
                                {userCard?.avatar && (
                                  <AvatarImage src={resolveApiUrl(userCard.avatar)} alt={displayName} />
                                )}
                                <AvatarFallback className="text-[11px]">
                                  {displayName.slice(0, 1).toUpperCase()}
                                </AvatarFallback>
                              </Avatar>
                              <div className="min-w-0">
                                <p className="truncate font-medium text-foreground">{displayName}</p>
                                <p className="text-[11px] text-muted-foreground">
                                  {t(`accessRequest.tiers.${ruleTier}`)}
                                  {rule.expiresAt
                                    ? ` · ${formatDateTime(rule.expiresAt, i18n.language)}`
                                    : ''}
                                </p>
                              </div>
                            </div>
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className="h-7 px-2 text-muted-foreground hover:text-destructive"
                              onClick={() => void handleRemoveRule(rule.ruleId)}
                              aria-label={t('common.delete')}
                            >
                              <Trash2 className="size-3.5" />
                            </Button>
                          </div>
                        )
                      })}
                    </div>
                  )}
                </div>
              </>
            ) : (
              <div className="rounded-xl border border-border/70 bg-muted/30 p-4 text-center text-xs text-muted-foreground">
                <Shield className="mx-auto mb-2 size-5 text-muted-foreground/60" />
                <p>{t('share.noManageAclHint')}</p>
              </div>
            )}
          </TabsContent>

          <TabsContent value="links" className="space-y-3">
            {canShare ? (
              <form
                onSubmit={(e) => void handleCreateLink(e)}
                className="space-y-3 rounded-xl border border-border/70 bg-muted/30 p-3.5"
              >
                <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                  <div className="space-y-1">
                    <Label className="text-xs">{t('share.modeLabel')}</Label>
                    <select
                      value={mode}
                      onChange={(e) =>
                        setMode(e.target.value as 'preview_only' | 'preview_and_download')
                      }
                      className="flex h-8 w-full rounded-lg border border-input bg-background px-2.5 text-xs"
                    >
                      <option value="preview_only">{t('share.modePreviewOnly')}</option>
                      {canDownloadNode && (
                        <option value="preview_and_download">
                          {t('share.modePreviewDownload')}
                        </option>
                      )}
                    </select>
                  </div>
                  <div className="space-y-1">
                    <Label className="text-xs">{t('share.scopeLabel')}</Label>
                    <select
                      value={accessScope}
                      onChange={(e) => setAccessScope(e.target.value as 'internal' | 'public')}
                      className="flex h-8 w-full rounded-lg border border-input bg-background px-2.5 text-xs"
                    >
                      <option value="internal">{t('share.scopeAuthenticated')}</option>
                      {allowPublicShares && (
                        <option value="public">{t('share.scopePublic')}</option>
                      )}
                    </select>
                  </div>
                </div>

                <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                  <div className="space-y-1">
                    <Label className="text-xs">{t('share.expiryLabel')}</Label>
                    <select
                      value={expiryDays}
                      onChange={(e) => setExpiryDays(e.target.value)}
                      className="flex h-8 w-full rounded-lg border border-input bg-background px-2.5 text-xs"
                    >
                      <option value="1">{t('share.expiry1d')}</option>
                      <option value="7">{t('share.expiry7d')}</option>
                      <option value="30">{t('share.expiry30d')}</option>
                      <option value="0">{t('share.expiryNever')}</option>
                    </select>
                  </div>
                  <div className="space-y-1">
                    <Label className="text-xs">{t('share.passwordLabel')}</Label>
                    <div className="relative">
                      <Input
                        type={showPassword ? 'text' : 'password'}
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        className="h-8 pr-8 text-xs"
                      />
                      <button
                        type="button"
                        onClick={() => setShowPassword((prev) => !prev)}
                        className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                        aria-label={showPassword ? t('share.hidePassword') : t('share.showPassword')}
                      >
                        {showPassword ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                      </button>
                    </div>
                  </div>
                  <div className="space-y-1">
                    <Label className="text-xs">{t('share.maxViewsLabel')}</Label>
                    <Input
                      type="number"
                      min="0"
                      value={maxViews}
                      onChange={(e) => setMaxViews(e.target.value)}
                      className="h-8 text-xs"
                    />
                  </div>
                </div>

                {canSelectAttachments && candidateError && <p role="alert">{candidateError}</p>}
                {canSelectAttachments && Boolean(candidates?.items.length) && (
                  <ShareAttachmentPicker
                    items={candidates!.items}
                    selected={selectedAttachments}
                    onChange={setSelectedAttachments}
                    requireDownload={mode === 'preview_and_download'}
                    allowAdd
                  />
                )}

                <Button type="submit" size="sm" disabled={creating} className="w-full gap-1.5">
                  <Link2 className="size-3.5" />
                  <span>{creating ? t('common.saving') : t('share.createButton')}</span>
                </Button>
              </form>
            ) : (
              <p className="rounded-xl border border-dashed p-4 text-center text-xs text-muted-foreground">
                {t('share.noSharePermHint')}
              </p>
            )}

            {createdToken && (
              <div className="space-y-2 rounded-lg border border-primary/25 bg-primary/[0.06] p-3 text-xs">
                <p className="font-medium text-foreground">{t('share.createdBanner')}</p>
                <div className="flex items-center gap-2">
                  <Input
                    readOnly
                    value={publicUrl || currentUrl}
                    className="h-8 flex-1 bg-background font-mono text-xs"
                  />
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-8 shrink-0 gap-1"
                    onClick={() => void copyText(publicUrl || currentUrl)}
                  >
                    <Copy className="size-3.5" />
                    <span>{t('common.copyLink')}</span>
                  </Button>
                </div>
              </div>
            )}

            {activeQrToken && (
              <div className="flex items-center justify-between gap-3 rounded-lg border bg-card p-3 text-xs">
                <div className="flex items-center gap-3">
                  <div ref={qrContainerRef} className="shrink-0 rounded-md border bg-white p-1">
                    <QRCodeSVG value={qrTargetUrl} size={72} includeMargin />
                  </div>
                  <div className="min-w-0 space-y-0.5">
                    <p className="font-medium">{t('share.qrTitle')}</p>
                    <p className="max-w-[200px] truncate font-mono text-[11px] text-muted-foreground">
                      {qrTargetUrl}
                    </p>
                  </div>
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 shrink-0 gap-1"
                  onClick={handleDownloadQrSvg}
                >
                  <Download className="size-3.5" />
                  <span>{t('share.downloadQrSvg')}</span>
                </Button>
              </div>
            )}

            {linksLoading ? (
              <div className="flex justify-center py-4">
                <Loader2 className="size-4 animate-spin text-muted-foreground" />
              </div>
            ) : links.length > 0 ? (
              <div className="max-h-40 space-y-1.5 overflow-y-auto custom-scrollbar">
                {links.map((link) => (
                  <div
                    key={link.shareId}
                    className="flex items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2 text-xs"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-1.5 font-medium">
                        <span>
                          {link.mode === 'preview_only'
                            ? t('share.modePreviewOnly')
                            : t('share.modePreviewDownload')}
                        </span>
                        {link.hasPassword && <Lock className="size-3 text-amber-600" />}
                      </div>
                      <p className="text-[11px] text-muted-foreground">
                        {link.accessScope === 'public'
                          ? t('share.scopePublic')
                          : t('share.scopeAuthenticated')}{' '}
                        · {t('share.viewsCount', { count: link.viewCount ?? 0 })}
                      </p>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {(link.token || sessionTokens[link.shareId]) && (
                        <>
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 px-2"
                            onClick={() => {
                              const tok = link.token || sessionTokens[link.shareId]
                              void copyText(
                                `${window.location.origin}${BASE_PATH}/share/${encodeURIComponent(tok)}`,
                              )
                            }}
                            aria-label={t('common.copyLink')}
                          >
                            <Copy className="size-3.5" />
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 px-2"
                            onClick={() =>
                              setSelectedQrToken(link.token || sessionTokens[link.shareId])
                            }
                            aria-label={t('share.showQr')}
                          >
                            <QrCode className="size-3.5" />
                          </Button>
                        </>
                      )}
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 px-2 text-destructive hover:text-destructive"
                        onClick={() => void handleRevoke(link.shareId)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            ) : null}
          </TabsContent>
        </Tabs>

        <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
          {canManageAcl && onOpenAdvancedAcl ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-8 gap-1.5 text-xs text-muted-foreground hover:text-foreground"
              onClick={onOpenAdvancedAcl}
              data-testid="unified-share-advanced-acl-btn"
            >
              <SlidersHorizontal className="size-3.5" />
              <span>{t('share.advancedAclLink')}</span>
            </Button>
          ) : (
            <span />
          )}
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-8 gap-1.5 text-xs"
            onClick={() => void handleCopyDocLink()}
          >
            {copiedDocLink ? <Check className="size-3.5 text-primary" /> : <Copy className="size-3.5" />}
            <span>{t('share.copyDocumentLink')}</span>
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
