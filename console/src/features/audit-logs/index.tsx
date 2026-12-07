import { useState } from 'react'
import { Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'

export function AuditLogsPage() {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [action, setAction] = useState('')
  const [outcome, setOutcome] = useState('')
  const [loading, setLoading] = useState(false)
  const [logs, setLogs] = useState<adminAPI.AuditFact[]>([])

  const handleSearch = async (e?: React.FormEvent, overrideToken?: string) => {
    e?.preventDefault()
    const token = (overrideToken ?? bearerToken).trim()
    if (!token) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setLoading(true)
    try {
      const res = await adminAPI.queryAuditLogs(token, {
        action: action.trim() || undefined,
        outcome: outcome || undefined,
        page: 1,
        pageSize: 50,
      })
      setLogs(res.items)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('auditLogs.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('auditLogs.subtitle')}</p>
        </div>

        <ElevatedBearerBar
          description={t('auditLogs.bearerNotice')}
          onUnlocked={(token) => void handleSearch(undefined, token)}
        />

        <Card>
          <CardContent className='pt-6'>
            <form onSubmit={(e) => void handleSearch(e)} className='flex flex-wrap gap-2'>
              <Input
                value={action}
                onChange={(e) => setAction(e.target.value)}
                placeholder={t('auditLogs.actionFilter')}
                className='max-w-xs'
              />
              <select
                value={outcome}
                onChange={(e) => setOutcome(e.target.value)}
                className='flex h-9 rounded-md border border-input bg-background px-3 text-sm'
              >
                <option value=''>{t('auditLogs.outcomeFilter')}</option>
                <option value='succeeded'>succeeded</option>
                <option value='allowed'>allowed</option>
                <option value='denied'>denied</option>
                <option value='failed'>failed</option>
              </select>
              <Button type='submit' disabled={loading} className='gap-1.5'>
                <Search className='size-4' />
                <span>{t('auditLogs.queryBtn')}</span>
              </Button>
            </form>
          </CardContent>
        </Card>

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Time</TableHead>
                <TableHead>Action</TableHead>
                <TableHead>Outcome</TableHead>
                <TableHead>Actor</TableHead>
                <TableHead>Object</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {logs.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className='py-10 text-center text-muted-foreground'>
                    {loading ? t('common.loading') : t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                logs.map((row) => (
                  <TableRow key={row.id}>
                    <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                      {new Date(row.occurredAt).toLocaleString()}
                    </TableCell>
                    <TableCell className='font-mono text-xs font-medium'>{row.action}</TableCell>
                    <TableCell>
                      <Badge
                        variant={
                          row.outcome === 'denied' || row.outcome === 'failed'
                            ? 'destructive'
                            : 'secondary'
                        }
                      >
                        {row.outcome}
                      </Badge>
                    </TableCell>
                    <TableCell className='max-w-[180px] truncate font-mono text-xs'>
                      {row.actor}
                    </TableCell>
                    <TableCell className='max-w-[180px] truncate font-mono text-xs'>
                      {row.object}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>
      </Main>
    </>
  )
}
