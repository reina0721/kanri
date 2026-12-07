import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, SearchCheck, Shield, ShieldAlert, ShieldOff, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import {
  capabilityLabel,
  effectLabel,
  presetDescription,
  presetKeyLabel,
  presetLabel,
  resolvePrincipalDisplay,
  resolveSpaceDisplay,
} from '@/lib/acl-i18n'
import { parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

function readExplainRule(raw: adminAPI.ACLRule | Record<string, unknown>, idx: number) {
  const r = raw as Record<string, unknown>
  const id = String(r.ruleId ?? r.RuleID ?? idx)
  const pKind = String(r.principalKind ?? r.PrincipalKind ?? '')
  const pId = String(r.principalId ?? r.PrincipalID ?? '')
  const caps = Array.isArray(r.capabilities)
    ? r.capabilities
    : Array.isArray(r.Capabilities)
      ? r.Capabilities
      : []
  return { id, pKind, pId, caps: caps.map(String) }
}

export function AclCenterPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  // Preset creation
  const [presetOpen, setPresetOpen] = useState(false)
  const [presetKey, setPresetKey] = useState('')
  const [presetName, setPresetName] = useState('')
  const [presetDesc, setPresetDesc] = useState('')
  const [presetAllow, setPresetAllow] = useState<adminAPI.Capability[]>(['browse', 'preview'])
  const [presetDeny, setPresetDeny] = useState<adminAPI.Capability[]>([])

  // Matrix target
  const [spaceId, setSpaceId] = useState('')
  const [nodeId, setNodeId] = useState('')
  const [principalKind, setPrincipalKind] = useState<'user' | 'team' | 'authenticated'>('user')
  const [principalId, setPrincipalId] = useState('')
  const [ruleMode, setRuleMode] = useState<'preset' | 'custom'>('preset')
  const [rulePresetKey, setRulePresetKey] = useState('online_viewer')
  const [ruleEffect, setRuleEffect] = useState<'allow' | 'deny'>('allow')
  const [ruleCaps, setRuleCaps] = useState<adminAPI.Capability[]>(['browse', 'preview'])
  const [ruleNote, setRuleNote] = useState('')

  // Explain
  const [explainUserId, setExplainUserId] = useState('')
  const [explainRes, setExplainRes] = useState<adminAPI.ACLExplainResponse | null>(null)

  // Employee Audit
  const [auditAccountId, setAuditAccountId] = useState('')
  const [auditRes, setAuditRes] = useState<adminAPI.UserACLAudit | null>(null)

  const presetsQ = useQuery({
    queryKey: ['acl-presets'],
    queryFn: () => adminAPI.listACLPresets(),
  })
  const spacesQ = useQuery({
    queryKey: ['admin-spaces'],
    queryFn: () => adminAPI.adminListSpaces(false),
  })
  const usersQ = useQuery({
    queryKey: ['admin-users-all'],
    queryFn: () => adminAPI.listAdminUsers({ page: 1, pageSize: 100 }),
  })
  const teamsQ = useQuery({
    queryKey: ['admin-teams'],
    queryFn: () => adminAPI.listTeams(),
  })

  const activeSpaceId = spaceId || spacesQ.data?.[0]?.spaceId || ''

  const rootNodesQ = useQuery({
    queryKey: ['space-root-nodes', activeSpaceId],
    queryFn: () => adminAPI.listSpaceTree(activeSpaceId),
    enabled: Boolean(activeSpaceId),
  })

  const targetAclQ = useQuery<{ rules: adminAPI.ACLRule[]; inheritParent: boolean }>({
    queryKey: ['target-acl', activeSpaceId, nodeId],
    queryFn: async () => {
      if (nodeId) {
        const res = await adminAPI.getNodeACL(activeSpaceId, nodeId)
        return { rules: res.rules ?? [], inheritParent: res.inheritParent }
      }
      const res = await adminAPI.getSpaceACL(activeSpaceId)
      return { rules: res.rules ?? [], inheritParent: true }
    },
    enabled: Boolean(activeSpaceId),
  })

  const createPresetMut = useMutation({
    mutationFn: adminAPI.createACLPreset,
    onSuccess: () => {
      toast.success(t('common.success'))
      setPresetOpen(false)
      setPresetKey('')
      setPresetName('')
      setPresetDesc('')
      void qc.invalidateQueries({ queryKey: ['acl-presets'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const addRuleMut = useMutation({
    mutationFn: () =>
      adminAPI.createACLRule(activeSpaceId, nodeId || null, {
        principalKind,
        principalId: principalKind === 'authenticated' ? undefined : principalId,
        inheritToChildren: true,
        note: ruleNote.trim() || undefined,
        ...(ruleMode === 'preset'
          ? { presetKey: rulePresetKey }
          : { effect: ruleEffect, capabilities: ruleCaps }),
      }),
    onSuccess: () => {
      toast.success(t('common.success'))
      setRuleNote('')
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleToggleInheritance = async (inheritParent: boolean) => {
    if (!activeSpaceId || !nodeId) return
    try {
      await adminAPI.setNodeACLInheritance(activeSpaceId, nodeId, inheritParent)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleDeleteRule = async (ruleId: string) => {
    if (!activeSpaceId) return
    try {
      await adminAPI.deleteACLRule(activeSpaceId, ruleId)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleRunExplain = async () => {
    if (!activeSpaceId) return
    try {
      const res = await adminAPI.explainACL(activeSpaceId, nodeId || null, explainUserId || undefined)
      setExplainRes(res)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleLoadAudit = async () => {
    if (!auditAccountId) return
    try {
      const res = await adminAPI.auditUserACL(auditAccountId)
      setAuditRes(res)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleRevokeAllDirect = async () => {
    if (!auditAccountId) return
    try {
      const res = await adminAPI.revokeAllUserDirectACL(auditAccountId)
      toast.success(t('acl.revokedDirectToast', { count: res.revokedCount }))
      await handleLoadAudit()
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const presets = presetsQ.data ?? []
  const spaces = spacesQ.data ?? []
  const users = usersQ.data?.items ?? []
  const teams = teamsQ.data ?? []
  const rules = targetAclQ.data?.rules ?? []
  const inheritParent = targetAclQ.data?.inheritParent ?? true

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('acl.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('acl.subtitle')}</p>
        </div>

        <Tabs defaultValue='matrix' className='space-y-4'>
          <TabsList>
            <TabsTrigger value='matrix' data-testid='acl-tab-matrix'>
              {t('acl.matrixTab')}
            </TabsTrigger>
            <TabsTrigger value='presets' data-testid='acl-tab-presets'>
              {t('acl.presetsTab')} ({presets.length})
            </TabsTrigger>
            <TabsTrigger value='audit' data-testid='acl-tab-audit'>
              {t('acl.auditTab')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='matrix' className='space-y-4'>
            <Card>
              <CardContent className='grid gap-4 pt-6 sm:grid-cols-2'>
                <div className='space-y-1.5'>
                  <Label>{t('acl.selectSpace')}</Label>
                  <select
                    value={activeSpaceId}
                    onChange={(e) => {
                      setSpaceId(e.target.value)
                      setNodeId('')
                      setExplainRes(null)
                    }}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='acl-space-select'
                  >
                    {spaces.map((sp) => (
                      <option key={sp.spaceId} value={sp.spaceId}>
                        {sp.name} ({sp.slug})
                      </option>
                    ))}
                  </select>
                </div>
                <div className='space-y-1.5'>
                  <Label>{t('acl.selectNode')}</Label>
                  <select
                    value={nodeId}
                    onChange={(e) => {
                      setNodeId(e.target.value)
                      setExplainRes(null)
                    }}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='acl-node-select'
                  >
                    <option value=''>{t('acl.spaceRoot')}</option>
                    {(rootNodesQ.data ?? []).map((nd) => (
                      <option key={nd.nodeId} value={nd.nodeId}>
                        [{nd.kind === 'folder' ? t('acl.nodeKindFolder') : t('acl.nodeKindFile')}]{' '}
                        {nd.name}
                      </option>
                    ))}
                  </select>
                </div>
              </CardContent>
            </Card>

            {nodeId && (
              <div className='flex items-center justify-between rounded-lg border bg-card p-4'>
                <div className='space-y-0.5'>
                  <p className='text-sm font-medium'>{t('acl.inheritParent')}</p>
                </div>
                <Switch
                  checked={inheritParent}
                  onCheckedChange={(v) => void handleToggleInheritance(v)}
                  data-testid='console-acl-inherit-switch'
                />
              </div>
            )}

            <div className='grid gap-4 lg:grid-cols-12'>
              <Card className='lg:col-span-7'>
                <CardHeader>
                  <CardTitle className='text-base'>
                    {t('acl.rulesPanelTitle', { count: rules.length })}
                  </CardTitle>
                </CardHeader>
                <CardContent className='space-y-4'>
                  <form
                    onSubmit={(e) => {
                      e.preventDefault()
                      addRuleMut.mutate()
                    }}
                    className='space-y-3 rounded-lg border bg-muted/20 p-4'
                  >
                    <div className='grid gap-3 sm:grid-cols-2'>
                      <select
                        value={principalKind}
                        onChange={(e) => {
                          setPrincipalKind(e.target.value as 'user' | 'team' | 'authenticated')
                          setPrincipalId('')
                        }}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                        data-testid='console-acl-principal-kind'
                      >
                        <option value='user'>{t('acl.principalKinds.user')}</option>
                        <option value='team'>{t('acl.principalKinds.team')}</option>
                        <option value='authenticated'>
                          {t('acl.principalKinds.authenticated')}
                        </option>
                      </select>

                      {principalKind === 'user' && (
                        <select
                          value={principalId}
                          onChange={(e) => setPrincipalId(e.target.value)}
                          className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                          required
                          data-testid='console-acl-principal-user'
                        >
                          <option value=''>{t('teams.selectUser')}</option>
                          {users.map((u) => (
                            <option key={u.accountId} value={u.accountId}>
                              {u.nickname || u.username} ({u.email})
                            </option>
                          ))}
                        </select>
                      )}

                      {principalKind === 'team' && (
                        <select
                          value={principalId}
                          onChange={(e) => setPrincipalId(e.target.value)}
                          className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                          required
                          data-testid='console-acl-principal-team'
                        >
                          <option value=''>{t('acl.selectTeam')}</option>
                          {teams.map((tm) => (
                            <option key={tm.teamId} value={tm.teamId}>
                              {tm.name} (
                              {tm.kind === 'department' ? t('teams.department') : t('teams.group')})
                            </option>
                          ))}
                        </select>
                      )}
                    </div>

                    <div className='flex gap-2 text-xs'>
                      <Button
                        type='button'
                        size='sm'
                        variant={ruleMode === 'preset' ? 'default' : 'outline'}
                        onClick={() => setRuleMode('preset')}
                      >
                        {t('acl.modePreset')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant={ruleMode === 'custom' ? 'default' : 'outline'}
                        onClick={() => setRuleMode('custom')}
                      >
                        {t('acl.modeCustom')}
                      </Button>
                    </div>

                    {ruleMode === 'preset' ? (
                      <select
                        value={rulePresetKey}
                        onChange={(e) => setRulePresetKey(e.target.value)}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                        data-testid='console-acl-preset-select'
                      >
                        {presets.map((p) => {
                          const label = presetLabel(t, p)
                          const desc = presetDescription(t, p)
                          return (
                            <option key={p.key} value={p.key}>
                              {desc ? `${label} — ${desc}` : label}
                            </option>
                          )
                        })}
                      </select>
                    ) : (
                      <div className='space-y-2'>
                        <div className='flex gap-4 text-xs'>
                          <label className='flex cursor-pointer items-center gap-1'>
                            <input
                              type='radio'
                              checked={ruleEffect === 'allow'}
                              onChange={() => setRuleEffect('allow')}
                            />
                            <span>{t('acl.effects.allowOption')}</span>
                          </label>
                          <label className='flex cursor-pointer items-center gap-1 text-destructive'>
                            <input
                              type='radio'
                              checked={ruleEffect === 'deny'}
                              onChange={() => setRuleEffect('deny')}
                            />
                            <span>{t('acl.effects.denyOption')}</span>
                          </label>
                        </div>
                        <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                          {adminAPI.ALL_CAPABILITIES.map((cap) => (
                            <label
                              key={cap}
                              title={cap}
                              className='flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1 text-xs'
                            >
                              <input
                                type='checkbox'
                                checked={ruleCaps.includes(cap)}
                                onChange={() =>
                                  setRuleCaps((prev) =>
                                    prev.includes(cap)
                                      ? prev.filter((x) => x !== cap)
                                      : [...prev, cap],
                                  )
                                }
                              />
                              <span>{capabilityLabel(t, cap)}</span>
                            </label>
                          ))}
                        </div>
                      </div>
                    )}

                    <div className='flex gap-2'>
                      <Input
                        value={ruleNote}
                        onChange={(e) => setRuleNote(e.target.value)}
                        placeholder={t('acl.notePlaceholder')}
                        className='flex-1 text-xs'
                      />
                      <Button
                        type='submit'
                        size='sm'
                        disabled={addRuleMut.isPending}
                        data-testid='console-acl-add-submit'
                      >
                        <Plus className='mr-1 size-4' />
                        {t('common.create')}
                      </Button>
                    </div>
                  </form>

                  <div className='space-y-2'>
                    {rules.length === 0 ? (
                      <p className='py-4 text-center text-xs text-muted-foreground'>
                        {t('common.empty')}
                      </p>
                    ) : (
                      rules.map((r) => (
                        <div
                          key={r.ruleId}
                          className='flex items-start justify-between gap-2 rounded-lg border p-3 text-xs'
                        >
                          <div className='space-y-1.5'>
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <Badge variant={r.effect === 'deny' ? 'destructive' : 'secondary'}>
                                {effectLabel(t, r.effect)}
                              </Badge>
                              <span
                                className='font-medium'
                                title={r.principalId ? `${r.principalKind}: ${r.principalId}` : undefined}
                              >
                                {resolvePrincipalDisplay(
                                  t,
                                  r.principalKind,
                                  r.principalId,
                                  users,
                                  teams,
                                )}
                              </span>
                              {r.presetKey && (
                                <Badge variant='outline' title={r.presetKey}>
                                  {presetKeyLabel(t, r.presetKey, presets)}
                                </Badge>
                              )}
                            </div>
                            <div className='flex flex-wrap gap-1'>
                              {r.capabilities.map((c) => (
                                <span
                                  key={c}
                                  title={c}
                                  className='rounded bg-muted px-1.5 py-0.5 text-[11px]'
                                >
                                  {capabilityLabel(t, c)}
                                </span>
                              ))}
                            </div>
                            {r.note && <p className='text-muted-foreground'>{r.note}</p>}
                          </div>
                          <Button
                            size='icon'
                            variant='ghost'
                            className='h-7 w-7 text-destructive'
                            onClick={() => void handleDeleteRule(r.ruleId)}
                          >
                            <Trash2 className='size-3.5' />
                          </Button>
                        </div>
                      ))
                    )}
                  </div>
                </CardContent>
              </Card>

              <Card className='lg:col-span-5'>
                <CardHeader>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <SearchCheck className='size-4 text-primary' />
                    <span>{t('acl.explainTitle')}</span>
                  </CardTitle>
                </CardHeader>
                <CardContent className='space-y-4'>
                  <div className='flex gap-2'>
                    <select
                      value={explainUserId}
                      onChange={(e) => setExplainUserId(e.target.value)}
                      className='flex h-9 flex-1 rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='console-acl-explain-user'
                    >
                      <option value=''>{t('acl.explainCurrentAdmin')}</option>
                      {users.map((u) => (
                        <option key={u.accountId} value={u.accountId}>
                          {u.nickname || u.username} ({u.email})
                        </option>
                      ))}
                    </select>
                    <Button
                      size='sm'
                      onClick={() => void handleRunExplain()}
                      data-testid='console-acl-explain-btn'
                    >
                      {t('acl.explainRun')}
                    </Button>
                  </div>

                  {explainRes && (
                    <div
                      className='space-y-3 rounded-lg border p-3 text-xs'
                      data-testid='console-acl-explain-result'
                    >
                      <div>
                        <p className='mb-1.5 font-semibold'>{t('acl.explainEffectiveCaps')}</p>
                        <div className='flex flex-wrap gap-1'>
                          {explainRes.effective.length === 0 ? (
                            <Badge variant='destructive'>
                              {explainRes.traverseOnly
                                ? t('acl.explainTraverseOnly')
                                : t('acl.explainNoAccess')}
                            </Badge>
                          ) : (
                            explainRes.effective.map((c) => (
                              <Badge key={c} variant='secondary' title={c}>
                                {capabilityLabel(t, c)}
                              </Badge>
                            ))
                          )}
                        </div>
                      </div>
                      {explainRes.matchedDenyRules?.length > 0 && (
                        <div className='border-t pt-2'>
                          <p className='flex items-center gap-1 font-semibold text-destructive'>
                            <ShieldAlert className='size-3.5' />
                            {t('acl.explainMatchedDeny', {
                              count: explainRes.matchedDenyRules.length,
                            })}
                          </p>
                          {explainRes.matchedDenyRules.map((raw, idx) => {
                            const r = readExplainRule(raw, idx)
                            return (
                              <div key={r.id} className='mt-1 rounded bg-destructive/10 p-1.5'>
                                {resolvePrincipalDisplay(t, r.pKind, r.pId, users, teams)} →{' '}
                                {r.caps.map((c) => capabilityLabel(t, c)).join('、')}
                              </div>
                            )
                          })}
                        </div>
                      )}
                      {explainRes.matchedAllowRules?.length > 0 && (
                        <div className='border-t pt-2'>
                          <p className='font-semibold text-muted-foreground'>
                            {t('acl.explainMatchedAllow', {
                              count: explainRes.matchedAllowRules.length,
                            })}
                          </p>
                          {explainRes.matchedAllowRules.map((raw, idx) => {
                            const r = readExplainRule(raw, idx)
                            return (
                              <div key={r.id} className='mt-1 rounded bg-muted/60 p-1.5'>
                                {resolvePrincipalDisplay(t, r.pKind, r.pId, users, teams)} →{' '}
                                {r.caps.map((c) => capabilityLabel(t, c)).join('、')}
                              </div>
                            )
                          })}
                        </div>
                      )}
                      {explainRes.blockedAncestorRules?.length > 0 && (
                        <div className='border-t pt-2'>
                          <p className='flex items-center gap-1 font-semibold text-amber-600'>
                            <ShieldOff className='size-3.5' />
                            {t('acl.explainBlockedAncestors', {
                              count: explainRes.blockedAncestorRules.length,
                            })}
                          </p>
                        </div>
                      )}
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>
          </TabsContent>

          <TabsContent value='presets' className='space-y-4'>
            <div className='flex justify-end'>
              <Button onClick={() => setPresetOpen(true)} className='gap-1.5'>
                <Plus className='size-4' />
                <span>{t('acl.createPreset')}</span>
              </Button>
            </div>

            <div className='grid gap-3 md:grid-cols-2'>
              {presets.map((p) => {
                const desc = presetDescription(t, p)
                return (
                  <Card key={p.presetId}>
                    <CardHeader className='flex flex-row items-start justify-between space-y-0 pb-2'>
                      <div>
                        <CardTitle className='flex items-center gap-2 text-base'>
                          <Shield className='size-4 text-primary' />
                          <span>{presetLabel(t, p)}</span>
                        </CardTitle>
                        <p className='font-mono text-xs text-muted-foreground'>{p.key}</p>
                      </div>
                      <div className='flex items-center gap-1'>
                        <Badge variant={p.builtin ? 'secondary' : 'outline'}>
                          {p.builtin ? t('acl.builtinBadge') : t('acl.customBadge')}
                        </Badge>
                        {!p.builtin && (
                          <Button
                            size='icon'
                            variant='ghost'
                            className='h-7 w-7 text-destructive'
                            onClick={async () => {
                              try {
                                await adminAPI.deleteACLPreset(p.presetId)
                                toast.success(t('common.success'))
                                void qc.invalidateQueries({ queryKey: ['acl-presets'] })
                              } catch (err) {
                                toast.error(parseAdminError(err).message)
                              }
                            }}
                          >
                            <Trash2 className='size-3.5' />
                          </Button>
                        )}
                      </div>
                    </CardHeader>
                    <CardContent className='space-y-2 text-xs'>
                      {desc && <p className='text-muted-foreground'>{desc}</p>}
                      <div className='flex flex-wrap gap-1'>
                        {p.allowCapabilities.map((c) => (
                          <Badge key={c} variant='secondary' title={c} className='text-[11px]'>
                            + {capabilityLabel(t, c)}
                          </Badge>
                        ))}
                        {p.denyCapabilities.map((c) => (
                          <Badge key={c} variant='destructive' title={c} className='text-[11px]'>
                            - {capabilityLabel(t, c)}
                          </Badge>
                        ))}
                      </div>
                    </CardContent>
                  </Card>
                )
              })}
            </div>
          </TabsContent>

          <TabsContent value='audit' className='space-y-4'>
            <Card>
              <CardContent className='flex flex-wrap items-end gap-3 pt-6'>
                <div className='min-w-[260px] flex-1 space-y-1.5'>
                  <Label>{t('acl.auditSelectUser')}</Label>
                  <select
                    value={auditAccountId}
                    onChange={(e) => setAuditAccountId(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  >
                    <option value=''>{t('teams.selectUser')}</option>
                    {users.map((u) => (
                      <option key={u.accountId} value={u.accountId}>
                        {u.nickname || u.username} ({u.email})
                      </option>
                    ))}
                  </select>
                </div>
                <Button onClick={() => void handleLoadAudit()}>{t('acl.auditRun')}</Button>
                {auditAccountId && (
                  <Button variant='destructive' onClick={() => void handleRevokeAllDirect()}>
                    {t('acl.revokeAllDirect')}
                  </Button>
                )}
              </CardContent>
            </Card>

            {auditRes && (
              <div className='grid gap-4 md:grid-cols-2'>
                <Card>
                  <CardHeader>
                    <CardTitle className='text-base'>
                      {t('acl.accessibleSpaces')} ({auditRes.accessibleSpaceIds.length})
                    </CardTitle>
                  </CardHeader>
                  <CardContent className='space-y-1 text-xs'>
                    {auditRes.accessibleSpaceIds.length === 0 ? (
                      <p className='text-muted-foreground'>{t('common.empty')}</p>
                    ) : (
                      auditRes.accessibleSpaceIds.map((id) => (
                        <div key={id} title={id} className='rounded border px-2.5 py-1.5'>
                          {resolveSpaceDisplay(id, spaces)}
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
                <Card>
                  <CardHeader>
                    <CardTitle className='text-base'>
                      {t('acl.directRules')} ({auditRes.directRules.length})
                    </CardTitle>
                  </CardHeader>
                  <CardContent className='space-y-2 text-xs'>
                    {auditRes.directRules.length === 0 ? (
                      <p className='text-muted-foreground'>{t('common.empty')}</p>
                    ) : (
                      auditRes.directRules.map((r) => (
                        <div key={r.ruleId} className='space-y-1 rounded border p-2'>
                          <div className='flex flex-wrap items-center gap-1.5'>
                            <Badge variant={r.effect === 'deny' ? 'destructive' : 'secondary'}>
                              {effectLabel(t, r.effect)}
                            </Badge>
                            <span className='font-medium'>
                              {r.targetKind === 'space'
                                ? resolveSpaceDisplay(r.targetId, spaces)
                                : `${t('acl.targetNodeLabel')}: ${r.targetId}`}
                            </span>
                          </div>
                          <div className='flex flex-wrap gap-1'>
                            {r.capabilities.map((c) => (
                              <span key={c} title={c} className='rounded bg-muted px-1.5 py-0.5'>
                                {capabilityLabel(t, c)}
                              </span>
                            ))}
                          </div>
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
              </div>
            )}
          </TabsContent>
        </Tabs>

        <Dialog open={presetOpen} onOpenChange={setPresetOpen}>
          <DialogContent className='sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle>{t('acl.createPreset')}</DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createPresetMut.mutate({
                  key: presetKey.trim().toLowerCase().replace(/[^a-z0-9_]/g, '_'),
                  name: presetName.trim(),
                  description: presetDesc.trim() || undefined,
                  allowCapabilities: presetAllow,
                  denyCapabilities: presetDeny,
                })
              }}
              className='space-y-4'
            >
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>{t('acl.presetKey')}</Label>
                  <Input
                    value={presetKey}
                    onChange={(e) => setPresetKey(e.target.value)}
                    placeholder='finance_auditor'
                    required
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('acl.presetName')}</Label>
                  <Input
                    value={presetName}
                    onChange={(e) => setPresetName(e.target.value)}
                    required
                  />
                </div>
              </div>
              <div className='space-y-1.5'>
                <Label>{t('acl.allowCaps')}</Label>
                <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                  {adminAPI.ALL_CAPABILITIES.map((cap) => (
                    <label
                      key={cap}
                      title={cap}
                      className='flex cursor-pointer items-center gap-1.5 text-xs'
                    >
                      <input
                        type='checkbox'
                        checked={presetAllow.includes(cap)}
                        onChange={() =>
                          setPresetAllow((prev) =>
                            prev.includes(cap) ? prev.filter((x) => x !== cap) : [...prev, cap],
                          )
                        }
                      />
                      <span>{capabilityLabel(t, cap)}</span>
                    </label>
                  ))}
                </div>
              </div>
              <div className='space-y-1.5'>
                <Label>{t('acl.denyCaps')}</Label>
                <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                  {adminAPI.ALL_CAPABILITIES.map((cap) => (
                    <label
                      key={cap}
                      title={cap}
                      className='flex cursor-pointer items-center gap-1.5 text-xs text-destructive'
                    >
                      <input
                        type='checkbox'
                        checked={presetDeny.includes(cap)}
                        onChange={() =>
                          setPresetDeny((prev) =>
                            prev.includes(cap) ? prev.filter((x) => x !== cap) : [...prev, cap],
                          )
                        }
                      />
                      <span>{capabilityLabel(t, cap)}</span>
                    </label>
                  ))}
                </div>
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setPresetOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={createPresetMut.isPending}>
                  {t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
