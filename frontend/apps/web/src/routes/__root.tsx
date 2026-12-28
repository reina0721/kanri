import { useEffect } from 'react'
import {
  Outlet,
  createRootRoute,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, Compass, Home, RotateCcw } from 'lucide-react'
import { AppProviders } from '@/providers/AppProviders'
import { Link } from '@/lib/navigation'
import { Button } from '@/components/ui/button'
import { isValidLocaleCode, type SupportedLocaleCode } from '@/lib/theme-storage'

const ERROR_COPY: Record<
  SupportedLocaleCode,
  { badge: string; title: string; desc: string; retry: string; home: string; details: string }
> = {
  'zh-Hans': {
    badge: '运行时异常',
    title: '页面渲染遇到意外错误',
    desc: '可以尝试重新加载当前视图，或返回工作台首页继续操作。',
    retry: '重试',
    home: '返回工作台首页',
    details: '错误详情',
  },
  'zh-Hant': {
    badge: '執行階段異常',
    title: '頁面渲染遇到意外錯誤',
    desc: '可以嘗試重新載入目前檢視，或返回工作台首頁繼續操作。',
    retry: '重試',
    home: '返回工作台首頁',
    details: '錯誤詳情',
  },
  en: {
    badge: 'Runtime Error',
    title: 'Something went wrong',
    desc: 'You can retry rendering this view or return to the workspace home.',
    retry: 'Retry',
    home: 'Back to Workspace Home',
    details: 'Error details',
  },
  ja: {
    badge: 'ランタイムエラー',
    title: 'ページの表示中に問題が発生しました',
    desc: '再試行するか、ワークスペースホームへ戻って操作を続けてください。',
    retry: '再試行',
    home: 'ワークスペースホームへ戻る',
    details: 'エラー詳細',
  },
  ko: {
    badge: '런타임 오류',
    title: '페이지를 표시하는 중 문제가 발생했습니다',
    desc: '다시 시도하거나 워크스페이스 홈으로 돌아가 작업을 계속할 수 있습니다.',
    retry: '다시 시도',
    home: '워크스페이스 홈으로 돌아가기',
    details: '오류 세부 정보',
  },
}

const BACK_HOME_COPY: Record<
  SupportedLocaleCode,
  { badge: string; title: string; desc: string; home: string }
> = {
  'zh-Hans': {
    badge: '404 · 页面未找到',
    title: '页面不存在或已被移动',
    desc: '你访问的地址可能已失效、被删除，或暂时无法访问。',
    home: '返回工作台首页',
  },
  'zh-Hant': {
    badge: '404 · 找不到頁面',
    title: '頁面不存在或已被移動',
    desc: '你造訪的網址可能已失效、被刪除，或暫時無法存取。',
    home: '返回工作台首頁',
  },
  en: {
    badge: '404 · Not Found',
    title: 'Page not found',
    desc: 'The page you are looking for may have been moved, deleted, or is no longer available.',
    home: 'Back to Workspace Home',
  },
  ja: {
    badge: '404 · ページが見つかりません',
    title: 'ページが存在しないか移動されました',
    desc: 'アクセスしようとした URL は削除されたか、現在利用できません。',
    home: 'ワークスペースホームへ戻る',
  },
  ko: {
    badge: '404 · 페이지를 찾을 수 없음',
    title: '페이지가 존재하지 않거나 이동되었습니다',
    desc: '요청하신 주소가 삭제되었거나 현재 접근할 수 없습니다.',
    home: '워크스페이스 홈으로 돌아가기',
  },
}

function RootLayout() {
  return (
    <AppProviders>
      <Outlet />
    </AppProviders>
  )
}

function RootNotFound() {
  const { t, i18n } = useTranslation('common')
  const locale: SupportedLocaleCode = isValidLocaleCode(i18n.language) ? i18n.language : 'zh-Hans'
  const copy = BACK_HOME_COPY[locale]

  return (
    <main className="flex min-h-dvh items-center justify-center bg-background px-6 py-16 text-foreground">
      <section className="w-full max-w-md rounded-2xl bg-card p-8 text-center shadow-(--dkf-shadow-air)">
        <div className="mx-auto mb-5 flex h-12 w-12 items-center justify-center rounded-2xl bg-(--dkf-accent-soft) text-(--dkf-accent-text)">
          <Compass className="h-6 w-6" aria-hidden="true" />
        </div>
        <p className="mb-2 inline-flex items-center rounded-full bg-muted px-3 py-1 text-xs font-medium text-muted-foreground tabular-nums">
          {copy.badge}
        </p>
        <h1 className="text-xl font-semibold tracking-tight text-foreground">
          {t('page404.heading', { defaultValue: copy.title })}
        </h1>
        <p className="mt-2 text-sm leading-relaxed text-muted-foreground">
          {t('page404.body', { defaultValue: copy.desc })}
        </p>
        <div className="mt-7 flex items-center justify-center">
          <Button asChild size="sm">
            <Link href="/">
              <Home className="h-4 w-4" aria-hidden="true" />
              <span>{copy.home}</span>
            </Link>
          </Button>
        </div>
      </section>
    </main>
  )
}

function RootError({ error, reset }: ErrorComponentProps) {
  const { t, i18n } = useTranslation('common')
  const locale: SupportedLocaleCode = isValidLocaleCode(i18n.language) ? i18n.language : 'zh-Hans'
  const copy = ERROR_COPY[locale]
  const errObj: Error & { digest?: string } =
    error instanceof Error ? (error as Error & { digest?: string }) : new Error(String(error))
  const isDev = import.meta.env.DEV

  useEffect(() => {
    console.error('[Kanri RootError]', errObj)
  }, [errObj])

  return (
    <main className="flex min-h-dvh items-center justify-center bg-background px-6 py-16 text-foreground">
      <section className="w-full max-w-lg rounded-2xl bg-card p-8 text-center shadow-(--dkf-shadow-air)">
        <div className="mx-auto mb-5 flex h-12 w-12 items-center justify-center rounded-2xl bg-(--dkf-danger-soft) text-(--dkf-danger-text)">
          <AlertTriangle className="h-6 w-6" aria-hidden="true" />
        </div>
        <p className="mb-2 inline-flex items-center rounded-full bg-muted px-3 py-1 text-xs font-medium text-muted-foreground">
          {copy.badge}
        </p>
        <h1 className="text-xl font-semibold tracking-tight text-foreground">
          {t('errorBoundary.heading', { defaultValue: copy.title })}
        </h1>
        <p className="mt-2 text-sm leading-relaxed text-muted-foreground">
          {t('errorBoundary.body', { defaultValue: copy.desc })}
        </p>

        <div className="mt-7 flex flex-wrap items-center justify-center gap-3">
          <Button type="button" size="sm" onClick={() => reset()}>
            <RotateCcw className="h-4 w-4" aria-hidden="true" />
            <span>{t('errorBoundary.tryRecoverButton', { defaultValue: copy.retry })}</span>
          </Button>
          <Button asChild variant="secondary" size="sm">
            <Link href="/">
              <Home className="h-4 w-4" aria-hidden="true" />
              <span>{copy.home}</span>
            </Link>
          </Button>
        </div>

        {(errObj.message || errObj.digest) && (
          <details
            open={isDev}
            className="mt-6 rounded-xl bg-muted/70 px-4 py-3 text-left text-xs text-muted-foreground"
          >
            <summary className="cursor-pointer select-none font-medium text-foreground/80">
              {t('errorBoundary.detailsSummary', { defaultValue: copy.details })}
            </summary>
            <div className="mt-2 space-y-1 break-all font-mono">
              {errObj.message ? <p>{errObj.message}</p> : null}
              {errObj.digest ? <p className="tabular-nums opacity-75">digest: {errObj.digest}</p> : null}
              {isDev && errObj.stack ? (
                <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap text-[11px] opacity-80">
                  {errObj.stack}
                </pre>
              ) : null}
            </div>
          </details>
        )}
      </section>
    </main>
  )
}

export const Route = createRootRoute({
  component: RootLayout,
  notFoundComponent: RootNotFound,
  errorComponent: RootError,
})
