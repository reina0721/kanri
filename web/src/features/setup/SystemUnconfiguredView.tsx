import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { Button } from '@/components/ui/button'
import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { useSessionStore } from '@/stores/session'
import { BookOpenCheck, ExternalLink, Moon, RefreshCw, ServerOff, Settings2, Sun } from 'lucide-react'
import { useTranslation } from 'react-i18next'

interface SystemUnconfiguredViewProps {
  mode: 'unconfigured' | 'unreachable'
}

export function SystemUnconfiguredView({ mode }: SystemUnconfiguredViewProps) {
  const { t } = useTranslation('kanri')
  const isLoading = useSessionStore((s) => s.isLoading)
  const consoleUrlHint = useSessionStore((s) => s.consoleUrlHint)
  const bootstrap = useSessionStore((s) => s.bootstrap)
  const designMode = useDesignModeStore((s) => s.mode)
  const setDesignMode = useDesignModeStore((s) => s.setMode)

  const isUnreachable = mode === 'unreachable'
  const toggleTheme = () => {
    const effective =
      designMode === 'system'
        ? window.matchMedia?.('(prefers-color-scheme: dark)').matches
          ? 'dark'
          : 'light'
        : designMode
    setDesignMode(effective === 'dark' ? 'light' : 'dark')
  }

  return (
    <div className="min-h-screen bg-background text-foreground flex flex-col">
      <header className="flex items-center justify-between px-6 py-4 border-b border-border/60">
        <div className="flex items-center gap-2.5">
          <div className="size-8 rounded-lg bg-primary/10 text-primary flex items-center justify-center">
            <BookOpenCheck className="size-4.5" />
          </div>
          <span className="font-semibold tracking-tight text-base">Kanri</span>
        </div>
        <div className="flex items-center gap-2">
          <LanguageSwitcher />
          <Button
            type="button"
            variant="outline"
            size="icon"
            onClick={toggleTheme}
            aria-label="Toggle theme"
          >
            {designMode === 'dark' ? (
              <Sun className="size-4" />
            ) : (
              <Moon className="size-4" />
            )}
          </Button>
        </div>
      </header>

      <main className="flex-1 flex items-center justify-center p-6">
        <div className="w-full max-w-lg rounded-2xl border border-border bg-card shadow-sm p-8 space-y-6">
          <div className="flex items-start gap-4">
            <div
              className={`size-12 rounded-xl flex items-center justify-center shrink-0 ${
                isUnreachable
                  ? 'bg-destructive/10 text-destructive'
                  : 'bg-amber-500/12 text-amber-600 dark:text-amber-400'
              }`}
            >
              {isUnreachable ? (
                <ServerOff className="size-6" />
              ) : (
                <Settings2 className="size-6" />
              )}
            </div>
            <div className="space-y-1.5">
              <div
                className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${
                  isUnreachable
                    ? 'border-red-200 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950/60 dark:text-red-300'
                    : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/60 dark:text-amber-200'
                }`}
              >
                <span
                  className={`size-1.5 rounded-full ${
                    isUnreachable ? 'bg-red-500' : 'bg-amber-500'
                  }`}
                />
                {isUnreachable
                  ? t('setup.unreachableBadge')
                  : t('setup.unconfiguredBadge')}
              </div>
              <h1 className="text-xl font-semibold tracking-tight text-foreground">
                {isUnreachable
                  ? t('setup.unreachableTitle')
                  : t('setup.unconfiguredTitle')}
              </h1>
              <p className="text-sm text-slate-600 dark:text-slate-300 leading-relaxed">
                {isUnreachable
                  ? t('setup.unreachableDesc')
                  : t('setup.unconfiguredDesc')}
              </p>
            </div>
          </div>

          {!isUnreachable && (
            <div className="rounded-xl bg-slate-50 dark:bg-slate-900/60 border border-border/70 p-4 text-xs text-slate-600 dark:text-slate-300 space-y-2">
              <p className="font-semibold text-foreground">{t('setup.nextStepsTitle')}</p>
              <ol className="list-decimal list-inside space-y-1.5 leading-relaxed">
                <li>{t('setup.stepOpenConsole')}</li>
                <li>{t('setup.stepCompleteWizard')}</li>
                <li>{t('setup.stepRefreshWeb')}</li>
              </ol>
            </div>
          )}

          {isUnreachable && (
            <div className="rounded-xl bg-slate-50 dark:bg-slate-900/60 border border-border/70 p-4 text-xs text-slate-600 dark:text-slate-300 space-y-2">
              <p className="font-semibold text-foreground">{t('setup.devHintTitle')}</p>
              <code className="block rounded-md bg-background px-3 py-2 font-mono text-foreground border border-border/70">
                cd backend &amp;&amp; make run
              </code>
            </div>
          )}

          <div className="flex flex-wrap items-center gap-3 pt-1">
            {!isUnreachable && (
              <Button asChild className="flex-1 min-w-[180px] !text-white hover:!text-white no-underline">
                <a
                  href={consoleUrlHint}
                  target="_blank"
                  rel="noreferrer"
                  className="!text-white hover:!text-white no-underline"
                >
                  <ExternalLink className="size-4 mr-2" />
                  {t('setup.openConsoleButton')}
                </a>
              </Button>
            )}
            <Button
              type="button"
              variant={isUnreachable ? 'default' : 'outline'}
              onClick={() => void bootstrap()}
              disabled={isLoading}
              className={isUnreachable ? 'w-full' : 'flex-1 min-w-[140px]'}
            >
              <RefreshCw
                className={`size-4 mr-2 ${isLoading ? 'animate-spin' : ''}`}
              />
              {isUnreachable ? t('setup.retryButton') : t('setup.recheckButton')}
            </Button>
          </div>
        </div>
      </main>
    </div>
  )
}
