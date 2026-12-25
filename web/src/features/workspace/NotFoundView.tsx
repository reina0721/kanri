import { Button } from '@kanri/design-system/office'
import { FileQuestion, Home } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

export function NotFoundView() {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()

  return (
    <div
      className="mx-auto flex min-h-[55vh] max-w-md flex-col items-center justify-center gap-3 px-6 py-16 text-center"
      data-testid="not-found-view"
    >
      <div className="flex size-14 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
        <FileQuestion className="size-7" />
      </div>
      <h1 className="text-xl font-semibold tracking-tight">{t('feishu.notFoundTitle')}</h1>
      <p className="text-sm text-muted-foreground">{t('feishu.notFoundDesc')}</p>
      <Button type="button" onClick={() => navigate('/')} className="mt-2 gap-1.5">
        <Home className="size-4" />
        {t('workbench.home')}
      </Button>
    </div>
  )
}
