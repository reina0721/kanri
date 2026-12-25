import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import {
  appendPatternToRulesText,
  CompiledIgnoreMatcher,
  UPLOAD_IGNORE_PRESETS,
  validateIgnoreRulesText,
  type UploadIgnorePresetId,
} from '@/lib/upload/ignoreRules'
import { cn } from '@/lib/utils'
import {
  AlertTriangle,
  BookOpen,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FlaskConical,
  Plus,
  ShieldAlert,
  Sparkles,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

const SYNTAX_EXAMPLES = [
  { pattern: '*.log', key: 'extWildcard' },
  { pattern: 'node_modules/', key: 'dirOnly' },
  { pattern: '/private/', key: 'rootAnchored' },
  { pattern: '**/temp/**', key: 'doubleStar' },
  { pattern: '!.env.example', key: 'negation' },
  { pattern: '# custom note', key: 'comment' },
] as const

interface IgnoreRulesEditorProps {
  patterns: string
  onPatternsChange: (next: string) => void
  presets?: UploadIgnorePresetId[]
  onPresetsChange?: (next: UploadIgnorePresetId[]) => void
  showPresets?: boolean
  showGuideDefaultOpen?: boolean
  showTester?: boolean
  disabled?: boolean
  compact?: boolean
  label?: string
  description?: string
  testIdPrefix?: string
}

export function IgnoreRulesEditor({
  patterns,
  onPatternsChange,
  presets = [],
  onPresetsChange,
  showPresets = true,
  showGuideDefaultOpen = false,
  showTester = true,
  disabled = false,
  compact = false,
  label,
  description,
  testIdPrefix = 'ignore-rules',
}: IgnoreRulesEditorProps) {
  const { t } = useTranslation('kanri')
  const [guideOpen, setGuideOpen] = useState(showGuideDefaultOpen)
  const [testPath, setTestPath] = useState('')
  const [expandedPreset, setExpandedPreset] = useState<UploadIgnorePresetId | null>(null)

  const issues = useMemo(() => validateIgnoreRulesText(patterns), [patterns])
  const activeRuleCount = useMemo(
    () =>
      patterns
        .replace(/\r\n/g, '\n')
        .split('\n')
        .filter((l) => {
          const s = l.trim()
          return s.length > 0 && !s.startsWith('#')
        }).length,
    [patterns],
  )

  const previewMatcher = useMemo(() => {
    const sources = []
    if (showPresets) {
      for (const preset of UPLOAD_IGNORE_PRESETS) {
        if (!presets.includes(preset.id)) continue
        sources.push({
          layer: 'preset' as const,
          sourceLabel: t(`uploadRules.presets.${preset.id}.title`),
          patternsText: preset.patterns,
          riskLevel: preset.riskLevel,
        })
      }
    }
    if (patterns.trim()) {
      sources.push({
        layer: 'global' as const,
        sourceLabel: label || t('uploadRules.customRulesTitle'),
        patternsText: patterns,
      })
    }
    return new CompiledIgnoreMatcher(sources)
  }, [showPresets, presets, patterns, label, t])

  const testResult = useMemo(() => {
    const clean = testPath.trim()
    if (!clean) return null
    return previewMatcher.evaluate(clean, clean.endsWith('/'))
  }, [previewMatcher, testPath])

  const togglePreset = (id: UploadIgnorePresetId) => {
    if (!onPresetsChange || disabled) return
    if (presets.includes(id)) {
      onPresetsChange(presets.filter((p) => p !== id))
    } else {
      onPresetsChange([...presets, id])
    }
  }

  return (
    <div className={cn('space-y-4', compact && 'space-y-3')} data-testid={`${testIdPrefix}-editor`}>
      {/* Built-in Safety & Hygiene Presets */}
      {showPresets && onPresetsChange && (
        <div className="space-y-2">
          <div className="flex items-center gap-1.5">
            <Sparkles className="size-3.5 text-primary" />
            <span className="text-xs font-semibold text-foreground">
              {t('uploadRules.presetsTitle')}
            </span>
          </div>
          <div className={cn('grid gap-2', compact ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-2')}>
            {UPLOAD_IGNORE_PRESETS.map((preset) => {
              const checked = presets.includes(preset.id)
              const isExpanded = expandedPreset === preset.id
              return (
                <div
                  key={preset.id}
                  className={cn(
                    'rounded-lg border p-2.5 text-xs transition-colors',
                    checked
                      ? 'border-primary/40 bg-primary/5'
                      : 'border-border/70 bg-background/60',
                  )}
                >
                  <div className="flex items-start gap-2">
                    <Checkbox
                      checked={checked}
                      disabled={disabled}
                      onCheckedChange={() => togglePreset(preset.id)}
                      aria-label={t(`uploadRules.presets.${preset.id}.title`)}
                      data-testid={`${testIdPrefix}-preset-${preset.id}`}
                      className="mt-0.5"
                    />
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <div className="flex items-center justify-between gap-1.5">
                        <span className="font-medium text-foreground">
                          {t(`uploadRules.presets.${preset.id}.title`)}
                        </span>
                        {preset.id === 'secrets' && (
                          <span className="inline-flex items-center gap-0.5 rounded-full bg-amber-500/15 px-1.5 py-0.2 text-[10px] font-medium text-amber-800 dark:text-amber-300">
                            <ShieldAlert className="size-2.5" />
                            {t('uploadRules.recommendedBadge')}
                          </span>
                        )}
                      </div>
                      <p className="text-[11px] leading-relaxed text-muted-foreground">
                        {t(`uploadRules.presets.${preset.id}.desc`)}
                      </p>
                      <button
                        type="button"
                        onClick={() => setExpandedPreset(isExpanded ? null : preset.id)}
                        className="inline-flex items-center gap-0.5 pt-0.5 text-[10px] text-primary hover:underline"
                      >
                        {isExpanded ? (
                          <ChevronDown className="size-3" />
                        ) : (
                          <ChevronRight className="size-3" />
                        )}
                        <span>{t('uploadRules.viewPresetPatterns')}</span>
                      </button>
                    </div>
                  </div>
                  {isExpanded && (
                    <pre className="mt-2 max-h-28 overflow-auto rounded bg-muted/60 p-2 font-mono text-[10px] leading-relaxed text-muted-foreground custom-scrollbar">
                      {preset.patterns}
                    </pre>
                  )}
                </div>
              )
            })}
          </div>
        </div>
      )}

      {/* Custom .gitignore / .kanriignore Pattern Editor */}
      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <Label className="text-xs font-semibold">
              {label || t('uploadRules.customRulesTitle')}
            </Label>
            {description && (
              <p className="text-[11px] text-muted-foreground">{description}</p>
            )}
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[11px] tabular-nums text-muted-foreground">
              {t('uploadRules.activeRuleCount', { count: activeRuleCount })}
            </span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-6 gap-1 px-2 text-[11px] text-primary"
              onClick={() => setGuideOpen((v) => !v)}
              data-testid={`${testIdPrefix}-guide-toggle`}
            >
              <BookOpen className="size-3" />
              <span>{t('uploadRules.syntaxGuideToggle')}</span>
            </Button>
          </div>
        </div>

        {/* Interactive Learning Cheatsheet */}
        {guideOpen && (
          <div
            className="rounded-xl border border-primary/20 bg-primary/5 p-3 space-y-2"
            data-testid={`${testIdPrefix}-syntax-guide`}
          >
            <p className="text-[11px] font-medium text-foreground">
              {t('uploadRules.syntaxGuideIntro')}
            </p>
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
              {SYNTAX_EXAMPLES.map((ex) => (
                <button
                  key={ex.key}
                  type="button"
                  disabled={disabled}
                  onClick={() => onPatternsChange(appendPatternToRulesText(patterns, ex.pattern))}
                  className="group flex items-start justify-between gap-2 rounded-lg border border-border/60 bg-background px-2.5 py-1.5 text-left transition-colors hover:border-primary/40"
                >
                  <div className="min-w-0">
                    <code className="font-mono text-[11px] font-semibold text-primary">
                      {ex.pattern}
                    </code>
                    <p className="text-[10px] text-muted-foreground">
                      {t(`uploadRules.syntaxExamples.${ex.key}`)}
                    </p>
                  </div>
                  <Plus className="mt-0.5 size-3.5 shrink-0 text-muted-foreground group-hover:text-primary" />
                </button>
              ))}
            </div>
          </div>
        )}

        <Textarea
          value={patterns}
          disabled={disabled}
          onChange={(e) => onPatternsChange(e.target.value)}
          rows={compact ? 6 : 8}
          placeholder={t('uploadRules.editorPlaceholder')}
          spellCheck={false}
          className="font-mono text-xs leading-relaxed"
          data-testid={`${testIdPrefix}-textarea`}
        />

        {issues.length > 0 && (
          <div className="flex items-center gap-1.5 text-[11px] text-destructive" role="alert">
            <AlertTriangle className="size-3.5 shrink-0" />
            <span>{t('uploadRules.validationExceeded')}</span>
          </div>
        )}
      </div>

      {/* Live Path Sandbox Tester */}
      {showTester && (
        <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5 space-y-2">
          <div className="flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground">
            <FlaskConical className="size-3.5 text-primary" />
            <span>{t('uploadRules.testPathLabel')}</span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={testPath}
              onChange={(e) => setTestPath(e.target.value)}
              placeholder={t('uploadRules.testPathPlaceholder')}
              className="h-7 flex-1 min-w-[200px] bg-background font-mono text-xs"
              data-testid={`${testIdPrefix}-tester-input`}
            />
            {testResult && (
              <span
                data-testid={`${testIdPrefix}-tester-result`}
                className={cn(
                  'inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-medium',
                  testResult.ignored
                    ? 'bg-amber-500/15 text-amber-800 dark:text-amber-200'
                    : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
                )}
              >
                {testResult.ignored ? (
                  <>
                    <AlertTriangle className="size-3" />
                    <span>
                      {t('uploadRules.testResultIgnoredWithSource', {
                        source: testResult.reason?.sourceLabel ?? '',
                        pattern: testResult.reason?.pattern ?? '',
                      })}
                    </span>
                  </>
                ) : (
                  <>
                    <CheckCircle2 className="size-3" />
                    <span>{t('uploadRules.testResultAllowed')}</span>
                  </>
                )}
              </span>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
