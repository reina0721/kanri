import { useState } from 'react'
import { AlertTriangle, FileSpreadsheet, Shield, SlidersHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

const KNOWN_FORMATS = [
  'docx',
  'docm',
  'dotx',
  'doc',
  'odt',
  'rtf',
  'wps',
  'xlsx',
  'xlsm',
  'xltx',
  'xls',
  'ods',
  'et',
  'pptx',
  'pptm',
  'ppsx',
  'potx',
  'ppt',
  'odp',
  'dps',
  'pdf',
  'eml',
  'msg',
  'epub',
] as const

function parseFormatCsv(val: unknown): string[] {
  if (Array.isArray(val)) {
    return val
      .map((v) => String(v).trim().toLowerCase().replace(/^\./, ''))
      .filter(Boolean)
  }
  if (typeof val !== 'string') return []
  return val
    .split(/[\s,;]+/)
    .map((v) => v.trim().toLowerCase().replace(/^\./, ''))
    .filter(Boolean)
}

function asBool(val: unknown, fallback: boolean): boolean {
  return typeof val === 'boolean' ? val : fallback
}

function asStr(val: unknown, fallback = ''): string {
  return typeof val === 'string' ? val : fallback
}

function asNum(val: unknown, fallback: number): number {
  if (typeof val === 'number' && Number.isFinite(val)) return val
  const parsed = Number(val)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback
}

function asNonNegNum(val: unknown, fallback: number): number {
  if (typeof val === 'number' && Number.isFinite(val) && val >= 0) return val
  if (typeof val === 'string' && val.trim() !== '') {
    const parsed = Number(val)
    if (Number.isFinite(parsed) && parsed >= 0) return parsed
  }
  return fallback
}

export function OfficePreviewPolicyCard({
  values,
  onChange,
}: {
  values: Record<string, unknown>
  onChange: (key: string, value: unknown) => void
}) {
  const { t } = useTranslation()
  const [numDrafts, setNumDrafts] = useState<Record<string, string>>({})

  const handleNumChange = (key: string, raw: string, min: number, max: number) => {
    setNumDrafts((prev) => ({ ...prev, [key]: raw }))
    if (raw.trim() !== '') {
      const n = Number(raw)
      if (Number.isFinite(n) && n >= min && n <= max) {
        onChange(key, Math.trunc(n))
      }
    }
  }

  const handleNumBlur = (key: string, fallback: number, min: number, max: number) => {
    const raw = numDrafts[key]
    if (raw === undefined) return
    setNumDrafts((prev) => {
      const next = { ...prev }
      delete next[key]
      return next
    })
    const n = Number(raw)
    const clamped =
      raw.trim() !== '' && Number.isFinite(n)
        ? Math.min(max, Math.max(min, Math.trunc(n)))
        : fallback
    onChange(key, clamped)
  }

  const strategy = asStr(values.conversionStrategy, 'external_preferred')
  const clientMode = asStr(values.officeClientViewerMode, 'download_allowed_only')
  const watermarkDeliveryMode = asStr(values.watermarkDeliveryMode, 'tiered')
  const rasterDriver = asStr(values.rasterizerDriver, 'disabled')
  const secureRasterMode = asStr(values.secureRasterMode, 'off')
  const disabledFormats = parseFormatCsv(values.disabledFormats)

  const toggleDisabledFormat = (ext: string) => {
    const next = disabledFormats.includes(ext)
      ? disabledFormats.filter((x) => x !== ext)
      : [...disabledFormats, ext]
    onChange('disabledFormats', next.join(','))
  }

  return (
    <Card data-testid='office-preview-policy-card'>
      <CardHeader className='pb-3'>
        <CardTitle className='flex items-center gap-2 text-base'>
          <SlidersHorizontal className='size-4 text-primary' />
          <span>{t('system.officePolicy.title')}</span>
          <Badge variant='outline' className='text-[10px]'>
            {t('system.officePolicy.readonlyBadge')}
          </Badge>
        </CardTitle>
        <CardDescription className='text-xs'>{t('system.officePolicy.desc')}</CardDescription>
      </CardHeader>
      <CardContent className='space-y-5'>
        {/* 1. Conversion Engine Routing & Gotenberg */}
        <div className='space-y-3 rounded-lg border p-3.5'>
          <div className='text-xs font-semibold'>{t('system.officePolicy.engineSection')}</div>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.conversionStrategy')}</Label>
              <select
                value={strategy}
                onChange={(e) => onChange('conversionStrategy', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                data-testid='office-policy-strategy'
              >
                <option value='external_preferred'>external_preferred</option>
                <option value='external_required'>external_required</option>
                <option value='libreoffice_cli'>libreoffice_cli</option>
                <option value='builtin_only'>builtin_only</option>
                <option value='client_only'>client_only</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.gotenbergApiVersion')}</Label>
              <select
                value={asStr(values.gotenbergApiVersion, 'auto')}
                onChange={(e) => onChange('gotenbergApiVersion', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                data-testid='office-policy-gotenberg-ver'
              >
                <option value='auto'>auto</option>
                <option value='v8'>v8</option>
                <option value='v9'>v9</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.maxSourceSizeMb')}</Label>
              <Input
                type='number'
                min={1}
                max={512}
                value={numDrafts.maxSourceSizeMb ?? String(asNum(values.maxSourceSizeMb, 64))}
                onChange={(e) => handleNumChange('maxSourceSizeMb', e.target.value, 1, 512)}
                onBlur={() => handleNumBlur('maxSourceSizeMb', 64, 1, 512)}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.maxConcurrent')}</Label>
              <Input
                type='number'
                min={1}
                max={32}
                value={
                  numDrafts.maxConcurrentConversions ??
                  String(asNum(values.maxConcurrentConversions, 4))
                }
                onChange={(e) => handleNumChange('maxConcurrentConversions', e.target.value, 1, 32)}
                onBlur={() => handleNumBlur('maxConcurrentConversions', 4, 1, 32)}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.gotenbergImageMaxDpi')}</Label>
              <Input
                type='number'
                min={0}
                max={600}
                value={
                  numDrafts.gotenbergImageMaxDpi ??
                  String(asNonNegNum(values.gotenbergImageMaxDpi, 150))
                }
                onChange={(e) => handleNumChange('gotenbergImageMaxDpi', e.target.value, 0, 600)}
                onBlur={() => handleNumBlur('gotenbergImageMaxDpi', 150, 0, 600)}
                className='font-mono text-xs'
                data-testid='office-policy-gotenberg-dpi'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.gotenbergImageQuality')}</Label>
              <Input
                type='number'
                min={0}
                max={100}
                value={
                  numDrafts.gotenbergImageQuality ??
                  String(asNonNegNum(values.gotenbergImageQuality, 85))
                }
                onChange={(e) => handleNumChange('gotenbergImageQuality', e.target.value, 0, 100)}
                onBlur={() => handleNumBlur('gotenbergImageQuality', 85, 0, 100)}
                className='font-mono text-xs'
                data-testid='office-policy-gotenberg-quality'
              />
            </div>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('system.officePolicy.libreofficeBinPath')}</Label>
              <Input
                value={asStr(values.libreofficeBinPath, '')}
                onChange={(e) => onChange('libreofficeBinPath', e.target.value)}
                placeholder='soffice'
                className='font-mono text-xs'
                data-testid='office-policy-lo-bin'
              />
            </div>
          </div>

          <div className='grid gap-2 sm:grid-cols-2'>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs font-normal'>
                {t('system.officePolicy.failoverToBuiltin')}
              </Label>
              <Switch
                checked={asBool(values.failoverToBuiltin, true)}
                onCheckedChange={(v) => onChange('failoverToBuiltin', v)}
              />
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs font-normal'>
                {t('system.officePolicy.landscapeSpreadsheets')}
              </Label>
              <Switch
                checked={asBool(values.gotenbergLandscapeSpreadsheets, true)}
                onCheckedChange={(v) => onChange('gotenbergLandscapeSpreadsheets', v)}
              />
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs font-normal'>
                {t('system.officePolicy.singlePageSheets')}
              </Label>
              <Switch
                checked={asBool(values.gotenbergSinglePageSheets, false)}
                onCheckedChange={(v) => onChange('gotenbergSinglePageSheets', v)}
              />
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs font-normal'>
                {t('system.officePolicy.nativeBookmarks')}
              </Label>
              <Switch
                checked={asBool(values.gotenbergNativeBookmarks, true)}
                onCheckedChange={(v) => onChange('gotenbergNativeBookmarks', v)}
              />
            </div>
          </div>
        </div>

        {/* 2. Security, Client-Native Viewer & High-Security Rasterization */}
        <div className='space-y-3 rounded-lg border p-3.5'>
          <div className='flex items-center gap-1.5 text-xs font-semibold'>
            <Shield className='size-3.5 text-primary' />
            <span>{t('system.officePolicy.securitySection')}</span>
          </div>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.clientViewerMode')}</Label>
              <select
                value={clientMode}
                onChange={(e) => onChange('officeClientViewerMode', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                data-testid='office-policy-client-mode'
              >
                <option value='download_allowed_only'>download_allowed_only</option>
                <option value='disabled'>disabled</option>
                <option value='always_with_overlay'>always_with_overlay</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.clientMaxFileMb')}</Label>
              <Input
                type='number'
                min={1}
                max={100}
                value={
                  numDrafts.officeClientMaxFileMb ?? String(asNum(values.officeClientMaxFileMb, 20))
                }
                onChange={(e) => handleNumChange('officeClientMaxFileMb', e.target.value, 1, 100)}
                onBlur={() => handleNumBlur('officeClientMaxFileMb', 20, 1, 100)}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('system.officePolicy.watermarkDeliveryMode')}</Label>
              <select
                value={watermarkDeliveryMode}
                onChange={(e) => onChange('watermarkDeliveryMode', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                data-testid='office-policy-watermark-delivery'
              >
                <option value='tiered'>tiered</option>
                <option value='server_always'>server_always</option>
              </select>
              <p className='text-[11px] text-muted-foreground'>
                {t('system.officePolicy.watermarkDeliveryHint')}
              </p>
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2 sm:col-span-2'>
              <div className='space-y-0.5 pr-3'>
                <Label className='text-xs font-normal'>
                  {t('system.officePolicy.clientPrefer')}
                </Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('system.officePolicy.clientPreferHint')}
                </p>
              </div>
              <Switch
                checked={asBool(values.officeClientPrefer, false)}
                onCheckedChange={(v) => onChange('officeClientPrefer', v)}
                data-testid='office-policy-client-prefer'
              />
            </div>
          </div>

          {clientMode === 'always_with_overlay' && (
            <div
              className='flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200'
              data-testid='office-policy-client-risk-warning'
            >
              <AlertTriangle className='mt-0.5 size-4 shrink-0' />
              <span>{t('system.officePolicy.clientRiskWarning')}</span>
            </div>
          )}

          <div className='grid gap-3 sm:grid-cols-3'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.rasterizerDriver')}</Label>
              <select
                value={rasterDriver}
                onChange={(e) => onChange('rasterizerDriver', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                data-testid='office-policy-raster-driver'
              >
                <option value='disabled'>disabled</option>
                <option value='pdftoppm_cli'>pdftoppm_cli</option>
                <option value='mutool_cli'>mutool_cli</option>
                <option value='http'>http</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.secureRasterMode')}</Label>
              <select
                value={secureRasterMode}
                onChange={(e) => onChange('secureRasterMode', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                data-testid='office-policy-secure-raster-mode'
              >
                <option value='off'>off</option>
                <option value='sensitivity_driven'>sensitivity_driven</option>
                <option value='preview_only'>preview_only</option>
                <option value='always'>always</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.secureRasterFallback')}</Label>
              <select
                value={asStr(values.secureRasterFallbackPolicy, 'fallback_watermarked_pdf')}
                onChange={(e) => onChange('secureRasterFallbackPolicy', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
              >
                <option value='fallback_watermarked_pdf'>fallback_watermarked_pdf</option>
                <option value='fail_closed'>fail_closed</option>
              </select>
            </div>
          </div>

          <div className='flex items-center justify-between rounded-md border px-3 py-2'>
            <Label className='text-xs font-normal'>
              {t('system.officePolicy.emailBlockRemoteImages')}
            </Label>
            <Switch
              checked={asBool(values.emailBlockRemoteImages, true)}
              onCheckedChange={(v) => onChange('emailBlockRemoteImages', v)}
            />
          </div>
        </div>

        {/* 3. Spreadsheet & Presentation Defaults */}
        <div className='space-y-3 rounded-lg border p-3.5'>
          <div className='flex items-center gap-1.5 text-xs font-semibold'>
            <FileSpreadsheet className='size-3.5 text-primary' />
            <span>{t('system.officePolicy.structuredSection')}</span>
          </div>
          <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.defaultSpreadsheetView')}</Label>
              <select
                value={asStr(values.defaultSpreadsheetView, 'grid')}
                onChange={(e) => onChange('defaultSpreadsheetView', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
              >
                <option value='grid'>grid</option>
                <option value='pdf'>pdf</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.defaultPresentationView')}</Label>
              <select
                value={asStr(values.defaultPresentationView, 'slides')}
                onChange={(e) => onChange('defaultPresentationView', e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
              >
                <option value='slides'>slides</option>
                <option value='pdf'>pdf</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.spreadsheetMaxRows')}</Label>
              <Input
                type='number'
                min={100}
                max={200000}
                value={
                  numDrafts.spreadsheetMaxRowsPerSheet ??
                  String(asNum(values.spreadsheetMaxRowsPerSheet, 50000))
                }
                onChange={(e) =>
                  handleNumChange('spreadsheetMaxRowsPerSheet', e.target.value, 100, 200000)
                }
                onBlur={() => handleNumBlur('spreadsheetMaxRowsPerSheet', 50000, 100, 200000)}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.spreadsheetPageSize')}</Label>
              <Input
                type='number'
                min={50}
                max={1000}
                value={
                  numDrafts.spreadsheetPageSize ?? String(asNum(values.spreadsheetPageSize, 200))
                }
                onChange={(e) => handleNumChange('spreadsheetPageSize', e.target.value, 50, 1000)}
                onBlur={() => handleNumBlur('spreadsheetPageSize', 200, 50, 1000)}
                className='font-mono text-xs'
              />
            </div>
          </div>
          <div className='grid gap-2 sm:grid-cols-2'>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs font-normal'>
                {t('system.officePolicy.hideHiddenSheets')}
              </Label>
              <Switch
                checked={asBool(values.hideHiddenSheetsOnPreviewOnly, true)}
                onCheckedChange={(v) => onChange('hideHiddenSheetsOnPreviewOnly', v)}
              />
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs font-normal'>
                {t('system.officePolicy.hideFormulas')}
              </Label>
              <Switch
                checked={asBool(values.hideFormulasOnPreviewOnly, true)}
                onCheckedChange={(v) => onChange('hideFormulasOnPreviewOnly', v)}
              />
            </div>
          </div>
        </div>

        {/* 4. Format Security Allow/Denylist Matrix */}
        <div className='space-y-2 rounded-lg border p-3.5'>
          <div className='text-xs font-semibold'>{t('system.officePolicy.formatMatrixTitle')}</div>
          <p className='text-[11px] text-muted-foreground'>
            {t('system.officePolicy.formatMatrixDesc')}
          </p>
          <div className='flex flex-wrap gap-1.5 pt-1' data-testid='office-policy-format-matrix'>
            {KNOWN_FORMATS.map((ext) => {
              const blocked = disabledFormats.includes(ext)
              return (
                <button
                  key={ext}
                  type='button'
                  onClick={() => toggleDisabledFormat(ext)}
                  className={`rounded-md border px-2 py-1 font-mono text-[11px] transition-colors ${
                    blocked
                      ? 'border-destructive/50 bg-destructive/10 text-destructive line-through'
                      : 'border-emerald-500/30 bg-emerald-500/5 text-foreground hover:bg-emerald-500/15'
                  }`}
                  data-testid={`office-format-toggle-${ext}`}
                >
                  .{ext}
                </button>
              )
            })}
          </div>
        </div>
      </CardContent>
    </Card>
  )
}
