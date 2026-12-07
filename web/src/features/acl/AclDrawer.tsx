import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import * as aclAPI from '@/lib/api/acl'
import { mapApiError } from '@/lib/api/errors'
import { listTeams } from '@/lib/api/syncClients'
import type {
  ACLExplainResponse,
  ACLPreset,
  ACLRule,
  Capability,
  SpaceNode,
  Team,
} from '@/lib/api/types'
import { ALL_CAPABILITIES } from '@/lib/capabilities'
import {
  CheckCircle2,
  Loader2,
  Plus,
  SearchCheck,
  Shield,
  ShieldAlert,
  ShieldOff,
  Trash2,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

function formatExplainRule(raw: ACLRule | Record<string, unknown>, idx: number) {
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

interface AclDrawerProps {
  open: boolean
  spaceId: string
  node: SpaceNode | null
  onClose: () => void
}

export function AclDrawer({ open, spaceId, node, onClose }: AclDrawerProps) {
  const { t } = useTranslation('kanri')

  const [loading, setLoading] = useState(false)
  const [inheritParent, setInheritParent] = useState(true)
  const [rules, setRules] = useState<ACLRule[]>([])
  const [presets, setPresets] = useState<ACLPreset[]>([])
  const [teams, setTeams] = useState<Team[]>([])

  // New rule builder
  const [principalKind, setPrincipalKind] = useState<'user' | 'team' | 'authenticated'>('user')
  const [principalId, setPrincipalId] = useState('')
  const [ruleMode, setRuleMode] = useState<'preset' | 'custom'>('preset')
  const [presetKey, setPresetKey] = useState('online_viewer')
  const [effect, setEffect] = useState<'allow' | 'deny'>('allow')
  const [selectedCaps, setSelectedCaps] = useState<Capability[]>(['browse', 'preview'])
  const [inheritToChildren, setInheritToChildren] = useState(true)
  const [note, setNote] = useState('')
  const [savingRule, setSavingRule] = useState(false)

  // Explain inspector
  const [explainAccountId, setExplainAccountId] = useState('')
  const [explainResult, setExplainResult] = useState<ACLExplainResponse | null>(null)
  const [explaining, setExplaining] = useState(false)

  const loadData = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const [presetList, teamList, aclRes] = await Promise.all([
        aclAPI.listACLPresets(),
        listTeams().catch(() => []),
        node ? aclAPI.getNodeACL(spaceId, node.nodeId) : aclAPI.getSpaceACL(spaceId),
      ])
      setPresets(presetList)
      if (presetList.length > 0 && !presetList.some((p) => p.key === presetKey)) {
        setPresetKey(presetList[0].key)
      }
      setTeams(teamList)
      setRules(aclRes.rules ?? [])
      if ('inheritParent' in aclRes) {
        setInheritParent(aclRes.inheritParent)
      } else {
        setInheritParent(true)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, node, presetKey, t])

  useEffect(() => {
    void loadData()
    setExplainResult(null)
  }, [loadData])

  const handleToggleInheritance = async (next: boolean) => {
    if (!node) return
    try {
      await aclAPI.setNodeACLInheritance(spaceId, node.nodeId, next)
      setInheritParent(next)
      toast.success(next ? t('acl.inheritActive') : t('acl.inheritBroken'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const toggleCapability = (cap: Capability) => {
    setSelectedCaps((prev) =>
      prev.includes(cap) ? prev.filter((c) => c !== cap) : [...prev, cap],
    )
  }

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault()
    if (principalKind !== 'authenticated' && !principalId.trim()) {
      toast.error(t('acl.principalIdPlaceholder'))
      return
    }
    if (ruleMode === 'custom' && selectedCaps.length === 0) {
      toast.error(t('acl.modeCustom'))
      return
    }

    setSavingRule(true)
    try {
      const payload: aclAPI.CreateACLRuleInput = {
        principalKind,
        principalId: principalKind === 'authenticated' ? undefined : principalId.trim(),
        inheritToChildren,
        note: note.trim() || undefined,
        ...(ruleMode === 'preset'
          ? { presetKey }
          : { effect, capabilities: selectedCaps }),
      }
      if (node) {
        await aclAPI.createNodeACLRule(spaceId, node.nodeId, payload)
      } else {
        await aclAPI.createSpaceACLRule(spaceId, payload)
      }
      setNote('')
      toast.success(t('acl.ruleAdded'))
      await loadData()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingRule(false)
    }
  }

  const handleDeleteRule = async (ruleId: string) => {
    try {
      await aclAPI.deleteACLRule(spaceId, ruleId)
      setRules((prev) => prev.filter((r) => r.ruleId !== ruleId))
      toast.success(t('acl.ruleDeleted'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleExplain = async (e: React.FormEvent) => {
    e.preventDefault()
    setExplaining(true)
    try {
      const res = node
        ? await aclAPI.explainNodeACL(spaceId, node.nodeId, explainAccountId.trim() || undefined)
        : await aclAPI.explainSpaceACL(spaceId, explainAccountId.trim() || undefined)
      setExplainResult(res)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setExplaining(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="flex max-h-[88vh] flex-col overflow-hidden sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Shield className="size-5 text-primary" />
            <span>{t('acl.title')}</span>
          </DialogTitle>
          <p className="text-xs text-muted-foreground">
            {node ? t('acl.targetNode', { name: node.name }) : t('acl.targetSpace')}
          </p>
        </DialogHeader>

        {node && (
          <div className="flex items-start justify-between gap-4 rounded-xl border bg-muted-surface/40 p-3.5">
            <div className="space-y-0.5">
              <div className="flex items-center gap-2 text-sm font-medium">
                <span>{t('acl.inheritParent')}</span>
                <span
                  className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                    inheritParent
                      ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                      : 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
                  }`}
                >
                  {inheritParent ? t('acl.inheritActive') : t('acl.inheritBroken')}
                </span>
              </div>
              <p className="text-xs text-muted-foreground">{t('acl.inheritParentDesc')}</p>
            </div>
            <input
              type="checkbox"
              checked={inheritParent}
              onChange={(e) => void handleToggleInheritance(e.target.checked)}
              className="mt-1 h-4 w-4 shrink-0 cursor-pointer accent-primary"
              data-testid="acl-inherit-toggle"
            />
          </div>
        )}

        <Tabs defaultValue="rules" className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <TabsList className="grid w-full grid-cols-2">
            <TabsTrigger value="rules" data-testid="acl-tab-rules">
              {t('acl.rulesTab')} ({rules.length})
            </TabsTrigger>
            <TabsTrigger value="explain" data-testid="acl-tab-explain">
              {t('acl.explainTab')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value="rules" className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1">
            {loading ? (
              <div className="flex justify-center py-8">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : (
              <>
                <div className="space-y-2">
                  {rules.length === 0 ? (
                    <p className="rounded-lg border border-dashed p-4 text-center text-xs text-muted-foreground">
                      {t('acl.noRules')}
                    </p>
                  ) : (
                    rules.map((rule) => (
                      <div
                        key={rule.ruleId}
                        className="flex items-start justify-between gap-3 rounded-lg border bg-card p-3 text-sm"
                      >
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span
                              className={`rounded px-1.5 py-0.5 text-[11px] font-semibold ${
                                rule.effect === 'deny'
                                  ? 'bg-destructive/15 text-destructive'
                                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                              }`}
                            >
                              {rule.effect === 'deny' ? t('acl.effectDeny') : t('acl.effectAllow')}
                            </span>
                            <span className="font-medium">
                              {rule.principalKind === 'authenticated'
                                ? t('acl.principalAuthenticated')
                                : `${rule.principalKind === 'team' ? t('acl.principalTeam') : t('acl.principalUser')}: ${rule.principalId}`}
                            </span>
                            {rule.presetKey && (
                              <span
                                title={rule.presetKey}
                                className="rounded bg-primary/10 px-1.5 py-0.5 text-[11px] text-primary"
                              >
                                {t(`acl.presets.${rule.presetKey}`, {
                                  defaultValue: rule.presetKey,
                                })}
                              </span>
                            )}
                          </div>
                          <div className="flex flex-wrap gap-1">
                            {rule.capabilities.map((cap) => (
                              <span
                                key={cap}
                                className="rounded bg-muted-surface px-1.5 py-0.5 text-[11px] text-muted-foreground"
                              >
                                {t(`acl.caps.${cap}`)}
                              </span>
                            ))}
                          </div>
                          {rule.note && (
                            <p className="text-xs text-muted-foreground">{rule.note}</p>
                          )}
                        </div>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          className="h-7 w-7 shrink-0 text-muted-foreground hover:text-destructive"
                          onClick={() => void handleDeleteRule(rule.ruleId)}
                        >
                          <Trash2 className="size-3.5" />
                        </Button>
                      </div>
                    ))
                  )}
                </div>

                <form
                  onSubmit={(e) => void handleAddRule(e)}
                  className="space-y-3 rounded-xl border bg-muted-surface/20 p-4"
                >
                  <h3 className="text-sm font-semibold">{t('acl.addRuleTitle')}</h3>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div className="space-y-1">
                      <Label className="text-xs">{t('acl.principalKind')}</Label>
                      <select
                        value={principalKind}
                        onChange={(e) => {
                          setPrincipalKind(e.target.value as 'user' | 'team' | 'authenticated')
                          setPrincipalId('')
                        }}
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                        data-testid="acl-principal-kind"
                      >
                        <option value="user">{t('acl.principalUser')}</option>
                        <option value="team">{t('acl.principalTeam')}</option>
                        <option value="authenticated">{t('acl.principalAuthenticated')}</option>
                      </select>
                    </div>

                    {principalKind === 'user' && (
                      <div className="space-y-1">
                        <Label className="text-xs">{t('acl.principalUser')}</Label>
                        <Input
                          value={principalId}
                          onChange={(e) => setPrincipalId(e.target.value)}
                          placeholder={t('acl.principalIdPlaceholder')}
                          data-testid="acl-principal-id"
                        />
                      </div>
                    )}

                    {principalKind === 'team' && (
                      <div className="space-y-1">
                        <Label className="text-xs">{t('acl.principalTeam')}</Label>
                        <select
                          value={principalId}
                          onChange={(e) => setPrincipalId(e.target.value)}
                          className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                          data-testid="acl-principal-team"
                        >
                          <option value="">{t('acl.selectTeamPlaceholder')}</option>
                          {teams.map((tm) => (
                            <option key={tm.teamId} value={tm.teamId}>
                              {tm.name} ({tm.kind})
                            </option>
                          ))}
                        </select>
                      </div>
                    )}
                  </div>

                  <div className="flex items-center gap-2 pt-1 text-xs">
                    <button
                      type="button"
                      onClick={() => setRuleMode('preset')}
                      className={`rounded-md px-2.5 py-1 font-medium ${
                        ruleMode === 'preset'
                          ? 'bg-primary text-primary-foreground'
                          : 'bg-muted-surface text-muted-foreground'
                      }`}
                    >
                      {t('acl.modePreset')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setRuleMode('custom')}
                      className={`rounded-md px-2.5 py-1 font-medium ${
                        ruleMode === 'custom'
                          ? 'bg-primary text-primary-foreground'
                          : 'bg-muted-surface text-muted-foreground'
                      }`}
                    >
                      {t('acl.modeCustom')}
                    </button>
                  </div>

                  {ruleMode === 'preset' ? (
                    <div className="space-y-1">
                      <Label className="text-xs">{t('acl.presetLabel')}</Label>
                      <select
                        value={presetKey}
                        onChange={(e) => setPresetKey(e.target.value)}
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                        data-testid="acl-preset-select"
                      >
                        {presets.map((p) => (
                          <option key={p.key} value={p.key}>
                            {p.builtin
                              ? t(`acl.presets.${p.key}`, { defaultValue: p.name })
                              : p.name}
                          </option>
                        ))}
                      </select>
                    </div>
                  ) : (
                    <div className="space-y-2">
                      <div className="flex items-center gap-3 text-xs">
                        <label className="flex cursor-pointer items-center gap-1.5">
                          <input
                            type="radio"
                            name="acl-effect"
                            checked={effect === 'allow'}
                            onChange={() => setEffect('allow')}
                          />
                          <span>{t('acl.effectAllow')}</span>
                        </label>
                        <label className="flex cursor-pointer items-center gap-1.5 text-destructive">
                          <input
                            type="radio"
                            name="acl-effect"
                            checked={effect === 'deny'}
                            onChange={() => setEffect('deny')}
                          />
                          <span>{t('acl.effectDeny')}</span>
                        </label>
                      </div>
                      <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
                        {ALL_CAPABILITIES.map((cap) => (
                          <label
                            key={cap}
                            className="flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1.5 text-xs"
                          >
                            <input
                              type="checkbox"
                              checked={selectedCaps.includes(cap)}
                              onChange={() => toggleCapability(cap)}
                              className="accent-primary"
                            />
                            <span className="truncate">{t(`acl.caps.${cap}`)}</span>
                          </label>
                        ))}
                      </div>
                    </div>
                  )}

                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label className="flex cursor-pointer items-center gap-2 text-xs">
                      <input
                        type="checkbox"
                        checked={inheritToChildren}
                        onChange={(e) => setInheritToChildren(e.target.checked)}
                        className="accent-primary"
                      />
                      <span>{t('acl.inheritToChildren')}</span>
                    </label>
                  </div>

                  <div className="flex items-center gap-2">
                    <Input
                      value={note}
                      onChange={(e) => setNote(e.target.value)}
                      placeholder={t('acl.notePlaceholder')}
                      className="flex-1 text-xs"
                    />
                    <Button
                      type="submit"
                      size="sm"
                      disabled={savingRule}
                      className="gap-1.5"
                      data-testid="acl-add-rule-btn"
                    >
                      <Plus className="size-3.5" />
                      <span>{t('acl.addRuleButton')}</span>
                    </Button>
                  </div>
                </form>
              </>
            )}
          </TabsContent>

          <TabsContent value="explain" className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1">
            <form onSubmit={(e) => void handleExplain(e)} className="flex items-end gap-2">
              <div className="flex-1 space-y-1">
                <Label className="text-xs">{t('acl.explainAccountLabel')}</Label>
                <Input
                  value={explainAccountId}
                  onChange={(e) => setExplainAccountId(e.target.value)}
                  placeholder="acc_..."
                  data-testid="acl-explain-account-input"
                />
              </div>
              <Button
                type="submit"
                size="sm"
                disabled={explaining}
                className="gap-1.5"
                data-testid="acl-explain-submit"
              >
                <SearchCheck className="size-4" />
                <span>{t('acl.explainButton')}</span>
              </Button>
            </form>

            {explainResult && (
              <div className="space-y-3 rounded-xl border bg-card p-4 text-sm">
                <div className="space-y-1.5">
                  <div className="flex items-center gap-1.5 text-xs font-semibold uppercase text-muted-foreground">
                    <CheckCircle2 className="size-3.5 text-primary" />
                    <span>{t('acl.effectiveCaps')}</span>
                  </div>
                  {explainResult.effective.length === 0 ? (
                    <p className="text-xs text-destructive">
                      {explainResult.traverseOnly
                        ? t('acl.traverseOnlyResult')
                        : t('acl.noEffectiveCaps')}
                    </p>
                  ) : (
                    <div className="flex flex-wrap gap-1.5">
                      {explainResult.effective.map((cap) => (
                        <span
                          key={cap}
                          className="rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:text-emerald-300"
                        >
                          {t(`acl.caps.${cap}`)}
                        </span>
                      ))}
                    </div>
                  )}
                </div>

                {explainResult.matchedDenyRules && explainResult.matchedDenyRules.length > 0 && (
                  <div className="space-y-1 border-t pt-2.5">
                    <div className="flex items-center gap-1.5 text-xs font-semibold text-destructive">
                      <ShieldAlert className="size-3.5" />
                      <span>
                        {t('acl.matchedDeny')} ({explainResult.matchedDenyRules.length})
                      </span>
                    </div>
                    {explainResult.matchedDenyRules.map((raw, idx) => {
                      const r = formatExplainRule(raw, idx)
                      return (
                        <div key={r.id} className="rounded bg-destructive/10 px-2.5 py-1.5 text-xs">
                          {r.pKind} {r.pId} → {r.caps.join(', ')}
                        </div>
                      )
                    })}
                  </div>
                )}

                {explainResult.matchedAllowRules && explainResult.matchedAllowRules.length > 0 && (
                  <div className="space-y-1 border-t pt-2.5">
                    <div className="text-xs font-semibold text-muted-foreground">
                      {t('acl.matchedAllow')} ({explainResult.matchedAllowRules.length})
                    </div>
                    {explainResult.matchedAllowRules.map((raw, idx) => {
                      const r = formatExplainRule(raw, idx)
                      return (
                        <div key={r.id} className="rounded bg-muted-surface/60 px-2.5 py-1.5 text-xs">
                          {r.pKind} {r.pId} → {r.caps.join(', ')}
                        </div>
                      )
                    })}
                  </div>
                )}

                {explainResult.blockedAncestorRules &&
                  explainResult.blockedAncestorRules.length > 0 && (
                    <div className="space-y-1 border-t pt-2.5">
                      <div className="flex items-center gap-1.5 text-xs font-semibold text-amber-700 dark:text-amber-300">
                        <ShieldOff className="size-3.5" />
                        <span>
                          {t('acl.blockedAncestors')} ({explainResult.blockedAncestorRules.length})
                        </span>
                      </div>
                      {explainResult.blockedAncestorRules.map((raw, idx) => {
                        const r = formatExplainRule(raw, idx)
                        return (
                          <div key={r.id} className="rounded bg-amber-500/10 px-2.5 py-1.5 text-xs">
                            {r.pKind} {r.pId} → {r.caps.join(', ')}
                          </div>
                        )
                      })}
                    </div>
                  )}
              </div>
            )}
          </TabsContent>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
