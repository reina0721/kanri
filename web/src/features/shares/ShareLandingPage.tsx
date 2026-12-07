import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { mapApiError } from '@/lib/api/errors'
import * as sharesAPI from '@/lib/api/shares'
import type { ShareAccessPayload } from '@/lib/api/types'
import { isImageFile, isPdfFile } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { BookOpenCheck, Download, Loader2, Lock } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'

export default function ShareLandingPage() {
  const { t } = useTranslation('kanri')
  const { token } = useParams()

  const [password, setPassword] = useState('')
  const [needsPassword, setNeedsPassword] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [data, setData] = useState<ShareAccessPayload | null>(null)

  const resolveShare = useCallback(
    async (pwd?: string) => {
      if (!token) return
      setLoading(true)
      setError(null)
      try {
        const res = await sharesAPI.accessShareLink(token, pwd)
        setData(res)
        setNeedsPassword(false)
      } catch (err) {
        const mapped = mapApiError(err, t('common.unknownError'))
        if (mapped.status === 401 || mapped.status === 403 || mapped.code?.includes('password')) {
          setNeedsPassword(true)
        }
        setError(mapped.message)
      } finally {
        setLoading(false)
      }
    },
    [token, t],
  )

  useEffect(() => {
    void resolveShare()
  }, [resolveShare])

  return (
    <div className="min-h-screen bg-background p-6">
      <div className="mx-auto max-w-4xl space-y-6">
        <div className="flex items-center gap-2 border-b pb-4">
          <BookOpenCheck className="size-6 text-primary" />
          <h1 className="text-lg font-semibold">{t('share.landingTitle')}</h1>
        </div>

        {loading ? (
          <div className="flex justify-center py-20">
            <Loader2 className="size-6 animate-spin text-muted-foreground" />
          </div>
        ) : needsPassword && !data ? (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void resolveShare(password)
            }}
            className="mx-auto max-w-sm space-y-4 rounded-xl border bg-card p-6"
          >
            <div className="flex items-center gap-2 text-sm font-medium">
              <Lock className="size-4 text-primary" />
              <span>{t('share.passwordRequired')}</span>
            </div>
            {error && <p className="text-xs text-destructive">{error}</p>}
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={t('share.passwordLabel')}
              required
            />
            <Button type="submit" className="w-full">
              {t('share.unlockButton')}
            </Button>
          </form>
        ) : error || !data ? (
          <div className="rounded-xl border p-12 text-center text-sm text-destructive">
            {error || t('common.unknownError')}
          </div>
        ) : (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 className="text-xl font-semibold">{data.name}</h2>
                <p className="text-xs text-muted-foreground">
                  {data.sizeBytes !== undefined ? formatBytes(data.sizeBytes) : ''}
                </p>
              </div>
              {data.downloadUrl && data.mode === 'preview_and_download' && (
                <Button asChild size="sm" className="gap-1.5">
                  <a href={data.downloadUrl} target="_blank" rel="noopener noreferrer">
                    <Download className="size-4" />
                    <span>{t('viewer.download')}</span>
                  </a>
                </Button>
              )}
            </div>

            <WatermarkShield
              enabled={data.mode === 'preview_only'}
              watermarkText="Kanri Shared Preview"
              disableDownload={data.mode === 'preview_only'}
            >
              <div className="overflow-hidden rounded-xl border bg-card p-4">
                {data.previewUrl && isImageFile(data.name, data.mimeType, data.previewKind) ? (
                  <img
                    src={data.previewUrl}
                    alt={data.name}
                    draggable={false}
                    className="mx-auto max-h-[75vh] object-contain"
                  />
                ) : data.previewUrl && isPdfFile(data.name, data.mimeType, data.previewKind) ? (
                  <iframe
                    title={data.name}
                    src={
                      data.mode === 'preview_only'
                        ? `${data.previewUrl}#toolbar=0`
                        : data.previewUrl
                    }
                    className="h-[75vh] w-full border-0"
                  />
                ) : data.previewUrl ? (
                  <iframe
                    title={data.name}
                    src={data.previewUrl}
                    className="h-[65vh] w-full border-0 bg-white"
                  />
                ) : (
                  <p className="py-12 text-center text-sm text-muted-foreground">
                    {t('viewer.binaryPreviewHint')}
                  </p>
                )}
              </div>
            </WatermarkShield>
          </div>
        )}
      </div>
    </div>
  )
}
