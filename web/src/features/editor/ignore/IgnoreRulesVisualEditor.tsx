import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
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
  ArrowDown,
  ArrowUp,
  BookOpen,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FlaskConical,
  FolderPlus,
  Plus,
  Redo2,
  ShieldAlert,
  Sparkles,
  Trash2,
  Undo2,
} from 'lucide-react'
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import type { VisualEditorHandle } from '../visualEditorTypes'
import {
  formatIgnoreRuleEntry,
  parseIgnoreDocument,
  parseIgnoreRuleText,
  serializeIgnoreDocument,
  type IgnoreRuleLine,
  type ParsedIgnoreDocument,
} from './ignoreRulesCodec'

const SYNTAX_EXAMPLES = [
  { pattern: '*.log', key: 'extWildcard' },
  { pattern: 'node_modules/', key: 'dirOnly' },
  { pattern: '/private/', key: 'rootAnchored' },
  { pattern: '**/temp/**', key: 'doubleStar' },
  { pattern: '!.env.example', key: 'negation' },
  { pattern: '# custom note', key: 'comment' },
] as const

export interface IgnoreRulesVisualEditorProps {
  initialValue: string
  filename: string
  onChange: (nextText: string) => void
}

const MAX_UNDO = 80

const IgnoreRulesVisualEditor = forwardRef<VisualEditorHandle, IgnoreRulesVisualEditorProps>(
  function IgnoreRulesVisualEditor({ initialValue, filename, onChange }, ref) {
    const { t } = useTranslation('editor')
    const { t: tKanri } = useTranslation('kanri')

    const [doc, setDoc] = useState<ParsedIgnoreDocument>(() => parseIgnoreDocument(initialValue))
    const [testPath, setTestPath] = useState('')
    const [presetsOpen, setPresetsOpen] = useState(false)
    const [guideOpen, setGuideOpen] = useState(false)
    const [newPattern, setNewPattern] = useState('')
    const [newNegated, setNewNegated] = useState(false)

    const undoStackRef = useRef<ParsedIgnoreDocument[]>([])
    const redoStackRef = useRef<ParsedIgnoreDocument[]>([])
    const [historyCounts, setHistoryCounts] = useState({ undo: 0, redo: 0 })
    const containerRef = useRef<HTMLDivElement | null>(null)

    const onChangeRef = useRef(onChange)
    useEffect(() => {
      onChangeRef.current = onChange
    }, [onChange])

    const currentText = useMemo(() => serializeIgnoreDocument(doc), [doc])
    const issues = useMemo(() => validateIgnoreRulesText(currentText), [currentText])

    const matcher = useMemo(
      () =>
        new CompiledIgnoreMatcher([
          {
            layer: 'space_file',
            sourceLabel: filename,
            patternsText: currentText,
          },
        ]),
      [filename, currentText],
    )

    const testResult = useMemo(() => {
      const clean = testPath.trim()
      if (!clean) return null
      return matcher.evaluate(clean, clean.endsWith('/'))
    }, [matcher, testPath])

    const commit = useCallback((updater: (prev: ParsedIgnoreDocument) => ParsedIgnoreDocument) => {
      setDoc((prev) => {
        undoStackRef.current = [...undoStackRef.current.slice(-(MAX_UNDO - 1)), prev]
        redoStackRef.current = []
        setHistoryCounts({ undo: undoStackRef.current.length, redo: 0 })
        const next = updater(prev)
        onChangeRef.current(serializeIgnoreDocument(next))
        return next
      })
    }, [])

    const handleUndo = useCallback(() => {
      const snap = undoStackRef.current.pop()
      if (!snap) return
      setDoc((prev) => {
        redoStackRef.current.push(prev)
        setHistoryCounts({ undo: undoStackRef.current.length, redo: redoStackRef.current.length })
        onChangeRef.current(serializeIgnoreDocument(snap))
        return snap
      })
    }, [])

    const handleRedo = useCallback(() => {
      const snap = redoStackRef.current.pop()
      if (!snap) return
      setDoc((prev) => {
        undoStackRef.current.push(prev)
        setHistoryCounts({ undo: undoStackRef.current.length, redo: redoStackRef.current.length })
        onChangeRef.current(serializeIgnoreDocument(snap))
        return snap
      })
    }, [])

    useImperativeHandle(
      ref,
      () => ({
        focus: () => containerRef.current?.focus(),
        undo: handleUndo,
        redo: handleRedo,
        scrollToLine: (line: number) => {
          const el = containerRef.current?.querySelector(`[data-ignore-line="${line}"]`)
          if (el instanceof HTMLElement) {
            el.scrollIntoView({ behavior: 'smooth', block: 'center' })
          }
        },
      }),
      [handleUndo, handleRedo],
    )

    const updateEntry = (id: string, patch: Partial<IgnoreRuleLine>) => {
      commit((prev) => ({
        ...prev,
        entries: prev.entries.map((en) =>
          en.id === id ? { ...en, ...patch, dirty: true } : en,
        ),
      }))
    }

    const deleteEntry = (id: string) => {
      commit((prev) => ({
        ...prev,
        entries: prev.entries.filter((en) => en.id !== id),
      }))
    }

    const moveEntry = (idx: number, delta: -1 | 1) => {
      const target = idx + delta
      if (target < 0 || target >= doc.entries.length) return
      commit((prev) => {
        const next = [...prev.entries]
        const [item] = next.splice(idx, 1)
        next.splice(target, 0, item!)
        return { ...prev, entries: next }
      })
    }

    const addRule = (rawPatternInput?: string) => {
      const raw = (rawPatternInput ?? newPattern).trim()
      if (!raw) return
      if (raw.startsWith('#')) {
        commit((prev) => ({
          ...prev,
          entries: [
            ...prev.entries,
            {
              id: `ig-sec-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
              kind: 'section',
              raw,
              title: raw.replace(/^#+\s*/, ''),
              lineNo: prev.entries.length + 1,
              dirty: true,
            },
          ],
        }))
        if (!rawPatternInput) setNewPattern('')
        return
      }
      const parsed = parseIgnoreRuleText(raw)
      const negated = rawPatternInput ? parsed.negated : parsed.negated || newNegated
      commit((prev) => ({
        ...prev,
        entries: [
          ...prev.entries,
          {
            id: `ig-rule-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
            kind: 'rule',
            raw,
            lineNo: prev.entries.length + 1,
            negated,
            dirOnly: parsed.dirOnly,
            rootAnchored: parsed.rootAnchored,
            pattern: parsed.pattern,
            dirty: true,
          },
        ],
      }))
      if (!rawPatternInput) {
        setNewPattern('')
        setNewNegated(false)
      }
    }

    const addSection = () => {
      commit((prev) => ({
        ...prev,
        entries: [
          ...prev.entries,
          {
            id: `ig-sec-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
            kind: 'section',
            raw: `# ${t('ignoreEditor.newSectionDefault')}`,
            title: t('ignoreEditor.newSectionDefault'),
            lineNo: prev.entries.length + 1,
            dirty: true,
          },
        ],
      }))
    }

    const applyPreset = (presetId: UploadIgnorePresetId) => {
      const preset = UPLOAD_IGNORE_PRESETS.find((p) => p.id === presetId)
      if (!preset) return
      let nextText = currentText
      for (const line of preset.patterns.split('\n')) {
        const clean = line.trim()
        if (!clean || clean.startsWith('#')) continue
        nextText = appendPatternToRulesText(nextText, clean)
      }
      if (nextText !== currentText) {
        commit(() => parseIgnoreDocument(nextText))
      }
    }

    const ruleStats = useMemo(() => {
      let exclude = 0
      let allow = 0
      for (const en of doc.entries) {
        if (en.kind !== 'rule') continue
        if (en.negated) allow += 1
        else exclude += 1
      }
      return { exclude, allow }
    }, [doc.entries])

    const matchedPattern = testResult?.reason?.pattern

    return (
      <div ref={containerRef} tabIndex={-1} className="space-y-4 focus:outline-none" data-testid="ignore-visual-editor">
        {/* Live Path Tester Sandbox */}
        <section className="rounded-xl border border-border/70 bg-muted/20 p-3.5 space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
              <FlaskConical className="size-3.5 text-primary" />
              <span>{tKanri('uploadRules.testPathLabel')}</span>
            </div>
            <span className="text-[11px] text-muted-foreground tabular-nums">
              {t('ignoreEditor.statsSummary', {
                exclude: ruleStats.exclude,
                allow: ruleStats.allow,
              })}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={testPath}
              onChange={(e) => setTestPath(e.target.value)}
              placeholder={tKanri('uploadRules.testPathPlaceholder')}
              className="h-8 flex-1 min-w-[200px] bg-background font-mono text-xs"
              data-testid="ignore-visual-tester-input"
            />
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-8 w-8"
              disabled={historyCounts.undo === 0}
              onClick={handleUndo}
              title={t('toolbar.undo')}
              aria-label={t('toolbar.undo')}
            >
              <Undo2 className="size-3.5" />
            </Button>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-8 w-8"
              disabled={historyCounts.redo === 0}
              onClick={handleRedo}
              title={t('toolbar.redo')}
              aria-label={t('toolbar.redo')}
            >
              <Redo2 className="size-3.5" />
            </Button>
          </div>

          {testResult && (
            <div
              className={cn(
                'flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-xs',
                testResult.ignored
                  ? 'border-amber-500/35 bg-amber-500/10 text-amber-900 dark:text-amber-200'
                  : 'border-emerald-500/35 bg-emerald-500/10 text-emerald-900 dark:text-emerald-200',
              )}
              data-testid="ignore-visual-tester-result"
            >
              {testResult.ignored ? (
                <ShieldAlert className="size-4 shrink-0" />
              ) : (
                <CheckCircle2 className="size-4 shrink-0" />
              )}
              <span className="font-medium">
                {testResult.ignored
                  ? tKanri('uploadRules.testResultIgnored', {
                      pattern: testResult.reason?.pattern ?? '',
                      line: testResult.reason?.lineNumber ?? 0,
                    })
                  : tKanri('uploadRules.testResultAllowed')}
              </span>
              {testResult.reason && (
                <span className="rounded bg-background/80 px-1.5 py-0.5 font-mono text-[11px]">
                  {testResult.reason.pattern}
                </span>
              )}
            </div>
          )}
        </section>

        {/* Collapsible Safety Presets & Syntax Guide */}
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-8 gap-1.5 text-xs"
            onClick={() => setPresetsOpen((v) => !v)}
            data-testid="ignore-presets-toggle"
          >
            <Sparkles className="size-3.5 text-primary" />
            <span>{t('ignoreEditor.insertPresets')}</span>
            {presetsOpen ? <ChevronDown className="size-3" /> : <ChevronRight className="size-3" />}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-8 gap-1.5 text-xs text-muted-foreground"
            onClick={() => setGuideOpen((v) => !v)}
          >
            <BookOpen className="size-3.5" />
            <span>{tKanri('uploadRules.syntaxGuideToggle')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="ml-auto h-8 gap-1.5 text-xs text-muted-foreground"
            onClick={addSection}
          >
            <FolderPlus className="size-3.5" />
            <span>{t('ignoreEditor.addSection')}</span>
          </Button>
        </div>

        {presetsOpen && (
          <div className="grid grid-cols-1 gap-2 rounded-xl border border-border/70 bg-muted/15 p-3 sm:grid-cols-2">
            {UPLOAD_IGNORE_PRESETS.map((preset) => (
              <div
                key={preset.id}
                className="flex items-start justify-between gap-2 rounded-lg border border-border/60 bg-background p-2.5"
              >
                <div className="min-w-0">
                  <p className="text-xs font-semibold text-foreground">
                    {tKanri(`uploadRules.presets.${preset.id}.title`)}
                  </p>
                  <p className="mt-0.5 text-[11px] text-muted-foreground">
                    {tKanri(`uploadRules.presets.${preset.id}.desc`)}
                  </p>
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  className="h-7 shrink-0 gap-1 px-2 text-[11px]"
                  onClick={() => applyPreset(preset.id)}
                  data-testid={`ignore-preset-add-${preset.id}`}
                >
                  <Plus className="size-3" />
                  <span>{t('ignoreEditor.appendPreset')}</span>
                </Button>
              </div>
            ))}
          </div>
        )}

        {guideOpen && (
          <div className="grid grid-cols-1 gap-1.5 rounded-xl border border-border/70 bg-muted/15 p-3 sm:grid-cols-2">
            {SYNTAX_EXAMPLES.map((ex) => (
              <button
                key={ex.pattern}
                type="button"
                onClick={() => addRule(ex.pattern)}
                className="flex items-center justify-between gap-2 rounded-lg border border-border/60 bg-background px-2.5 py-1.5 text-left text-xs transition-colors hover:border-primary/40"
              >
                <code className="font-mono text-[11px] font-medium text-primary">{ex.pattern}</code>
                <span className="truncate text-[11px] text-muted-foreground">
                  {tKanri(`uploadRules.syntaxExamples.${ex.key}`)}
                </span>
              </button>
            ))}
          </div>
        )}

        {issues.length > 0 && (
          <div className="flex items-start gap-2 rounded-xl border border-destructive/35 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            <AlertTriangle className="mt-0.5 size-4 shrink-0" />
            <div className="space-y-0.5">
              {issues.map((issue, idx) => (
                <p key={idx}>{issue.code}</p>
              ))}
            </div>
          </div>
        )}

        {/* Rule rows list */}
        <div className="space-y-1.5 rounded-xl border border-border/70 bg-card/40 p-3">
          {doc.entries.filter((e) => e.kind !== 'blank').length === 0 ? (
            <p className="py-8 text-center text-xs text-muted-foreground">
              {t('ignoreEditor.emptyHint')}
            </p>
          ) : (
            doc.entries.map((entry, idx) => {
              if (entry.kind === 'blank') return null
              const lineNum = idx + 1
              const formatted = formatIgnoreRuleEntry(entry).trim()
              const isMatched = Boolean(matchedPattern && formatted === matchedPattern)

              if (entry.kind === 'section') {
                return (
                  <div
                    key={entry.id}
                    data-ignore-line={lineNum}
                    className="group/sec flex items-center gap-2 pt-2 first:pt-0"
                  >
                    <span className="w-7 shrink-0 text-right font-mono text-[10px] tabular-nums text-muted-foreground/60">
                      {lineNum}
                    </span>
                    <span className="font-mono text-xs font-bold text-primary">#</span>
                    <input
                      type="text"
                      value={entry.title ?? ''}
                      onChange={(e) => updateEntry(entry.id, { title: e.target.value })}
                      className="flex-1 bg-transparent text-xs font-semibold text-foreground focus:outline-none focus:underline"
                    />
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="h-6 w-6 opacity-0 transition-opacity hover:text-destructive group-hover/sec:opacity-100"
                      onClick={() => deleteEntry(entry.id)}
                      aria-label={t('blockHandle.delete')}
                    >
                      <Trash2 className="size-3" />
                    </Button>
                  </div>
                )
              }

              return (
                <div
                  key={entry.id}
                  data-ignore-line={lineNum}
                  data-testid={`ignore-rule-row-${idx}`}
                  className={cn(
                    'group/rule flex flex-wrap items-center gap-2 rounded-lg border px-2 py-1.5 transition-colors',
                    isMatched
                      ? 'border-amber-500/60 bg-amber-500/12 ring-1 ring-amber-500/30'
                      : 'border-border/50 bg-background/70 hover:border-border',
                  )}
                >
                  <span className="w-6 shrink-0 text-right font-mono text-[10px] tabular-nums text-muted-foreground/60">
                    {lineNum}
                  </span>

                  <button
                    type="button"
                    onClick={() => updateEntry(entry.id, { negated: !entry.negated })}
                    className={cn(
                      'h-6 shrink-0 rounded-full border px-2 text-[11px] font-medium transition-colors',
                      entry.negated
                        ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'border-amber-500/35 bg-amber-500/10 text-amber-800 dark:text-amber-300',
                    )}
                    data-testid={`ignore-rule-negate-${idx}`}
                  >
                    {entry.negated ? t('ignoreEditor.badgeAllow') : t('ignoreEditor.badgeIgnore')}
                  </button>

                  <Input
                    value={entry.pattern ?? ''}
                    onChange={(e) => updateEntry(entry.id, { pattern: e.target.value })}
                    className="h-7 flex-1 min-w-[140px] bg-background font-mono text-xs"
                    data-testid={`ignore-rule-pattern-${idx}`}
                  />

                  <div className="flex items-center gap-1">
                    <button
                      type="button"
                      onClick={() => updateEntry(entry.id, { rootAnchored: !entry.rootAnchored })}
                      title={t('ignoreEditor.rootAnchoredHint')}
                      className={cn(
                        'h-6 rounded border px-1.5 font-mono text-[10px] transition-colors',
                        entry.rootAnchored
                          ? 'border-primary/40 bg-primary/15 text-primary'
                          : 'border-border/60 text-muted-foreground hover:text-foreground',
                      )}
                    >
                      /...
                    </button>
                    <button
                      type="button"
                      onClick={() => updateEntry(entry.id, { dirOnly: !entry.dirOnly })}
                      title={t('ignoreEditor.dirOnlyHint')}
                      className={cn(
                        'h-6 rounded border px-1.5 font-mono text-[10px] transition-colors',
                        entry.dirOnly
                          ? 'border-primary/40 bg-primary/15 text-primary'
                          : 'border-border/60 text-muted-foreground hover:text-foreground',
                      )}
                    >
                      /
                    </button>
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="h-6 w-6 text-muted-foreground"
                      disabled={idx <= 0}
                      onClick={() => moveEntry(idx, -1)}
                      aria-label={t('blockHandle.moveUp')}
                    >
                      <ArrowUp className="size-3" />
                    </Button>
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="h-6 w-6 text-muted-foreground"
                      disabled={idx >= doc.entries.length - 1}
                      onClick={() => moveEntry(idx, 1)}
                      aria-label={t('blockHandle.moveDown')}
                    >
                      <ArrowDown className="size-3" />
                    </Button>
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="h-6 w-6 text-muted-foreground hover:text-destructive"
                      onClick={() => deleteEntry(entry.id)}
                      aria-label={t('blockHandle.delete')}
                    >
                      <Trash2 className="size-3" />
                    </Button>
                  </div>
                </div>
              )
            })
          )}
        </div>

        {/* Add new rule */}
        <div className="flex flex-wrap items-center gap-2 rounded-xl border border-dashed border-border/80 bg-muted/15 p-3">
          <button
            type="button"
            onClick={() => setNewNegated((v) => !v)}
            className={cn(
              'h-8 shrink-0 rounded-md border px-2.5 text-xs font-medium transition-colors',
              newNegated
                ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                : 'border-amber-500/35 bg-amber-500/10 text-amber-800 dark:text-amber-300',
            )}
          >
            {newNegated ? t('ignoreEditor.badgeAllow') : t('ignoreEditor.badgeIgnore')}
          </button>
          <Input
            value={newPattern}
            onChange={(e) => setNewPattern(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Enter') {
                e.preventDefault()
                addRule()
              }
            }}
            placeholder={t('ignoreEditor.newRulePlaceholder')}
            className="h-8 flex-1 min-w-[180px] bg-background font-mono text-xs"
            data-testid="ignore-new-rule-input"
          />
          <Button
            type="button"
            size="sm"
            variant="secondary"
            className="h-8 gap-1 text-xs"
            disabled={!newPattern.trim()}
            onClick={() => addRule()}
            data-testid="ignore-add-rule-btn"
          >
            <Plus className="size-3.5" />
            <span>{t('ignoreEditor.addRule')}</span>
          </Button>
        </div>
      </div>
    )
  },
)

export default IgnoreRulesVisualEditor
