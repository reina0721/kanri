import { useState } from 'react'
import { Eye, EyeOff, KeyRound, Loader2, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'

export function SecretsPanel() {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [resource, setResource] = useState('')
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<adminAPI.AdminSecretPayload | null>(null)
  const [revealedKeys, setRevealedKeys] = useState<Record<string, boolean>>({})

  const handleInspect = async (e?: React.FormEvent, overrideToken?: string) => {
    e?.preventDefault()
    const target = resource.trim()
    if (!target) return
    const tok = (overrideToken ?? bearerToken).trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setLoading(true)
    setRevealedKeys({})
    try {
      const payload = await adminAPI.getAdminSecret(tok, target)
      setResult(payload)
    } catch (err) {
      setResult(null)
      toast.error(parseAdminError(err).message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className='space-y-4'>
      <ElevatedBearerBar
        description={t('system.secrets.elevatedDesc')}
        onUnlocked={(tok) => {
          if (resource.trim()) void handleInspect(undefined, tok)
        }}
      />

      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <KeyRound className='size-4 text-primary' />
            <span>{t('system.secrets.title')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('system.secrets.desc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <form onSubmit={(e) => void handleInspect(e)} className='flex flex-wrap gap-2'>
            <Input
              value={resource}
              onChange={(e) => setResource(e.target.value)}
              placeholder={t('system.secrets.resourcePlaceholder')}
              className='max-w-sm font-mono text-sm'
              required
            />
            <Button type='submit' size='sm' disabled={loading}>
              {loading ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <Search className='mr-1.5 size-4' />
              )}
              {t('system.secrets.inspectBtn')}
            </Button>
          </form>

          {result && (
            <div className='space-y-2 rounded-lg border p-3 text-xs'>
              <div className='flex items-center justify-between'>
                <span className='font-mono font-semibold'>{result.resource}</span>
                <Badge variant='secondary'>
                  {t('system.secrets.keyCount', { count: Object.keys(result.values ?? {}).length })}
                </Badge>
              </div>
              <div className='space-y-1.5'>
                {Object.entries(result.values ?? {}).map(([k, v]) => {
                  const revealed = Boolean(revealedKeys[k])
                  return (
                    <div
                      key={k}
                      className='flex items-center justify-between gap-2 rounded bg-muted/40 px-2.5 py-1.5'
                    >
                      <div className='min-w-0'>
                        <span className='font-mono font-medium'>{k}: </span>
                        <span className='font-mono text-muted-foreground'>
                          {revealed ? JSON.stringify(v) : '••••••••••••'}
                        </span>
                      </div>
                      <Button
                        type='button'
                        size='icon'
                        variant='ghost'
                        className='h-6 w-6 shrink-0'
                        onClick={() =>
                          setRevealedKeys((prev) => ({ ...prev, [k]: !prev[k] }))
                        }
                      >
                        {revealed ? <EyeOff className='size-3.5' /> : <Eye className='size-3.5' />}
                      </Button>
                    </div>
                  )
                })}
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
