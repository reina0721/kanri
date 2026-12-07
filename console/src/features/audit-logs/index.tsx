import { useState } from 'react'
import { KeyRound, Search } from 'lucide-react'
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
import { Main } from '@/components/layout/main'

export function AuditLogsPage() {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const setBearerToken = useAuthStore((s) => s.auth.setBearerToken)

  const [action, setAction] = useState('')
  const [outcome, setOutcome] = useState('')
  const [loading, setLoading] = useState(false)
  const [logs, setLogs] = useState<adminAPI.AuditFact[]>([])

  const handleMintToken = async () => {
    try {
      const res = await adminAPI.createCompliancePAT(`console-audit-${Date.now()}`)
      setBearerToken(res.token)
      toast.success(t('common.success'))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleSearch = async (e?: React.FormEvent) => {
    e?.preventDefault()
    if (!bearerToken.trim()) {
      toast.error(t('auditLogs.tokenPlaceholder'))
      return
    }
    setLoading(true)
    try {
      const res = await adminAPI.queryAuditLogs(bearerToken.trim(), {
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

        <Card>
          <CardContent className='space-y-3 pt-6'>
            <p className='text-xs text-muted-foreground'>{t('auditLogs.bearerNotice')}</p>
            <div className='flex flex-wrap gap-2'>
              <Input
                type='password'
                value={bearerToken}
                onChange={(e) => setBearerToken(e.target.value)}
                placeholder={t('auditLogs.tokenPlaceholder')}
                className='max-w-md font-mono text-xs'
              />
              <Button variant='outline' onClick={() => void handleMintToken()} className='gap-1.5'>
                <KeyRound className='size-4' />
                <span>{t('auditLogs.mintToken')}</span>
              </Button>
            </div>
            <form onSubmit={(e) => void handleSearch(e)} className='flex flex-wrap gap-2 pt-2'>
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
