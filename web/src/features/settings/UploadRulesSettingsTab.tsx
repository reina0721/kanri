import { Button } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import { IgnoreRulesEditor } from '@/features/workspace/IgnoreRulesEditor'
import { mapApiError } from '@/lib/api/errors'
import type { UploadIgnorePresetId, UploadPreflightMode } from '@/lib/upload/ignoreRules'
import { useSpacesStore } from '@/stores/spaces'
import { useUserSettingsStore } from '@/stores/userSettings'
import { FolderKanban, Loader2, Save, ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export function UploadRulesSettingsTab() {
  const { t } = useTranslation('kanri')
  const uploadIgnore = useUserSettingsStore((s) => s.uploadIgnore)
  const setUploadIgnore = useUserSettingsStore((s) => s.setUploadIgnore)
  const spaces = useSpacesStore((s) => s.spaces)

  const [presets, setPresets] = useState<UploadIgnorePresetId[]>(uploadIgnore.enabledPresets)
  const [globalPatterns, setGlobalPatterns] = useState(uploadIgnore.globalPatterns)
  const [respectLocal, setRespectLocal] = useState(uploadIgnore.respectLocalGitignore)
  const [respectSpace, setRespectSpace] = useState(uploadIgnore.respectSpaceIgnore)
  const [preflightMode, setPreflightMode] = useState<UploadPreflightMode>(
    uploadIgnore.preflightMode,
  )
  const [selectedSpaceId, setSelectedSpaceId] = useState<string>(spaces[0]?.spaceId ?? '')
  const [spacePatternsMap, setSpacePatternsMap] = useState<Record<string, string>>(
    () => ({ ...uploadIgnore.spacePatterns }),
  )
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    setPresets(uploadIgnore.enabledPresets)
    setGlobalPatterns(uploadIgnore.globalPatterns)
    setRespectLocal(uploadIgnore.respectLocalGitignore)
    setRespectSpace(uploadIgnore.respectSpaceIgnore)
    setPreflightMode(uploadIgnore.preflightMode)
    setSpacePatternsMap({ ...uploadIgnore.spacePatterns })
  }, [uploadIgnore])

  useEffect(() => {
    if (!selectedSpaceId && spaces.length > 0) {
      setSelectedSpaceId(spaces[0]!.spaceId)
    }
  }, [selectedSpaceId, spaces])

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      await setUploadIgnore(
        {
          enabledPresets: presets,
          globalPatterns,
          spacePatterns: spacePatternsMap,
          respectLocalGitignore: respectLocal,
          respectSpaceIgnore: respectSpace,
          preflightMode,
        },
        true,
      )
      toast.success(t('uploadRules.rulesSavedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <form
      onSubmit={(e) => void handleSave(e)}
      className="space-y-6 rounded-xl border bg-card p-6"
      data-testid="settings-upload-rules-panel"
    >
      <div className="space-y-1 border-b pb-4">
        <div className="flex items-center gap-2">
          <ShieldCheck className="size-4 text-primary" />
          <h2 className="text-base font-semibold">{t('uploadRules.settingsTitle')}</h2>
        </div>
        <p className="text-xs text-muted-foreground">{t('uploadRules.settingsDesc')}</p>
      </div>

      {/* Behavior Switches */}
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="ur-preflight-mode">{t('uploadRules.preflightModeLabel')}</Label>
          <select
            id="ur-preflight-mode"
            value={preflightMode}
            onChange={(e) => setPreflightMode(e.target.value as UploadPreflightMode)}
            data-testid="upload-rules-preflight-mode"
            className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
          >
            <option value="smart">{t('uploadRules.preflightModeSmart')}</option>
            <option value="always">{t('uploadRules.preflightModeAlways')}</option>
            <option value="silent">{t('uploadRules.preflightModeSilent')}</option>
          </select>
        </div>

        <div className="space-y-2.5 pt-1">
          <div className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2">
            <div>
              <Label className="text-xs font-medium">{t('uploadRules.respectLocalGitignore')}</Label>
              <p className="text-[11px] text-muted-foreground">
                {t('uploadRules.respectLocalGitignoreDesc')}
              </p>
            </div>
            <Switch checked={respectLocal} onCheckedChange={setRespectLocal} />
          </div>
          <div className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2">
            <div>
              <Label className="text-xs font-medium">{t('uploadRules.respectSpaceIgnore')}</Label>
              <p className="text-[11px] text-muted-foreground">
                {t('uploadRules.respectSpaceIgnoreDesc')}
              </p>
            </div>
            <Switch checked={respectSpace} onCheckedChange={setRespectSpace} />
          </div>
        </div>
      </div>

      {/* Global Presets & Rules */}
      <div className="border-t pt-5">
        <IgnoreRulesEditor
          presets={presets}
          onPresetsChange={setPresets}
          patterns={globalPatterns}
          onPatternsChange={setGlobalPatterns}
          label={t('uploadRules.globalPatternsLabel')}
          description={t('uploadRules.globalPatternsDesc')}
          testIdPrefix="global-upload-rules"
        />
      </div>

      {/* Per-Space Personal Rules */}
      {spaces.length > 0 && (
        <div className="space-y-3 border-t pt-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="space-y-0.5">
              <div className="flex items-center gap-1.5">
                <FolderKanban className="size-4 text-primary" />
                <h3 className="text-sm font-semibold">{t('uploadRules.perSpacePersonalTitle')}</h3>
              </div>
              <p className="text-xs text-muted-foreground">
                {t('uploadRules.perSpacePersonalDesc')}
              </p>
            </div>
            <select
              value={selectedSpaceId}
              onChange={(e) => setSelectedSpaceId(e.target.value)}
              aria-label={t('uploadRules.selectSpaceLabel')}
              data-testid="personal-space-rules-select"
              className="h-8 rounded-md border border-input bg-background px-2.5 text-xs"
            >
              {spaces.map((sp) => (
                <option key={sp.spaceId} value={sp.spaceId}>
                  {sp.name}
                  {spacePatternsMap[sp.spaceId]?.trim() ? ' ●' : ''}
                </option>
              ))}
            </select>
          </div>

          {selectedSpaceId && (
            <IgnoreRulesEditor
              showPresets={false}
              showTester
              patterns={spacePatternsMap[selectedSpaceId] ?? ''}
              onPatternsChange={(next) =>
                setSpacePatternsMap((prev) => ({ ...prev, [selectedSpaceId]: next }))
              }
              label={t('uploadRules.spacePersonalEditorLabel', {
                spaceName: spaces.find((s) => s.spaceId === selectedSpaceId)?.name ?? '',
              })}
              testIdPrefix="personal-space-rules"
            />
          )}
        </div>
      )}

      <div className="flex justify-end border-t pt-4">
        <Button
          type="submit"
          size="sm"
          disabled={saving}
          className="gap-1.5"
          data-testid="upload-rules-save-btn"
        >
          {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
          <span>{saving ? t('common.saving') : t('common.save')}</span>
        </Button>
      </div>
    </form>
  )
}
