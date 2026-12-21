import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CheckCircle2, Download, FileSpreadsheet, Loader2, Upload, XCircle } from 'lucide-react'
import pLimit from 'p-limit'
import Papa from 'papaparse'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useFileDropPaste } from '@/lib/file-drop-paste'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

interface CsvImportDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCompleted: () => void
}

interface ParsedUserRow {
  rowNum: number
  email: string
  username: string
  password: string
  nickname: string
  roles: string[]
  teams: string[]
  department: string
  jobTitle: string
  mustChangePassword?: boolean
  validationError?: string
  status: 'pending' | 'success' | 'failed'
  resultError?: string
}

const SAMPLE_CSV = [
  'email,username,password,nickname,roles,teams,department,jobTitle',
  'alice@example.com,alice,ChangeMe123!,Alice Zhang,,engineering,Engineering,Engineer',
  'bob@example.com,bob,ChangeMe123!,Bob Li,security_auditor,acme-corp;security,Security,Auditor',
].join('\n')

function triggerTextDownload(filename: string, content: string) {
  const blob = new Blob([content], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export function CsvImportDialog({ open, onOpenChange, onCompleted }: CsvImportDialogProps) {
  const { t } = useTranslation()
  const [rawCsv, setRawCsv] = useState('')
  const [rows, setRows] = useState<ParsedUserRow[]>([])
  const [running, setRunning] = useState(false)
  const [processed, setProcessed] = useState(0)
  const cancelRef = useRef(false)

  const { dragActive: csvDragActive, dropHandlers: csvDropHandlers } = useFileDropPaste({
    disabled: running,
    allowPaste: false,
    accept: ['.csv', 'text/csv', 'text/plain'],
    maxFiles: 1,
    onFiles: (files) => {
      const f = files[0]
      if (!f) return
      void f.text().then((text) => parseCsvText(text))
    },
  })

  const loginCfgQ = useQuery({
    queryKey: ['rc-namespace', 'security.login'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('security.login'),
    enabled: open,
    retry: false,
  })

  const maxRows =
    typeof loginCfgQ.data?.values?.adminBatchImportMaxRows === 'number' &&
    loginCfgQ.data.values.adminBatchImportMaxRows > 0
      ? loginCfgQ.data.values.adminBatchImportMaxRows
      : 500
  const requireTeam = Boolean(loginCfgQ.data?.values?.requireTeamOnAdminCreate)

  const parseCsvText = (csvText: string) => {
    setRawCsv(csvText)
    if (!csvText.trim()) {
      setRows([])
      return
    }
    const parsed = Papa.parse<Record<string, string>>(csvText, {
      header: true,
      skipEmptyLines: 'greedy',
      transformHeader: (h) => h.trim().toLowerCase(),
    })

    const seenEmails = new Set<string>()
    const seenUsernames = new Set<string>()

    const nextRows: ParsedUserRow[] = parsed.data.map((rec, idx) => {
      const email = (rec.email || '').trim()
      const username = (rec.username || '').trim()
      const password = (rec.password || '').trim()
      const nickname = (rec.nickname || '').trim()
      const rolesRaw = (rec.roles || '').trim()
      const roles = rolesRaw
        ? rolesRaw
            .split(/[;|]/)
            .map((r) => r.trim())
            .filter(Boolean)
        : []
      const teamsRaw = (rec.teams || rec.team || rec.organization || '').trim()
      const teams = teamsRaw
        ? teamsRaw
            .split(/[;|]/)
            .map((tm) => tm.trim())
            .filter(Boolean)
        : []
      const department = (rec.department || '').trim()
      const jobTitle = (rec.jobtitle || rec.job_title || '').trim()
      const mcpRaw = (rec.mustchangepassword || rec.must_change_password || '').trim().toLowerCase()
      const mustChangePassword =
        mcpRaw === 'true' || mcpRaw === '1' || mcpRaw === 'yes'
          ? true
          : mcpRaw === 'false' || mcpRaw === '0' || mcpRaw === 'no'
            ? false
            : undefined

      let validationError: string | undefined
      if (!email || !email.includes('@')) {
        validationError = t('users.csv.errEmail')
      } else if (username.length < 2) {
        validationError = t('users.csv.errUsername')
      } else if (password.length < 8) {
        validationError = t('users.csv.errPassword')
      } else if (requireTeam && teams.length === 0) {
        validationError = t('users.csv.errTeamRequired')
      } else if (seenEmails.has(email.toLowerCase())) {
        validationError = t('users.csv.errDuplicateEmail')
      } else if (seenUsernames.has(username.toLowerCase())) {
        validationError = t('users.csv.errDuplicateUsername')
      }
      if (email) seenEmails.add(email.toLowerCase())
      if (username) seenUsernames.add(username.toLowerCase())

      return {
        rowNum: idx + 2,
        email,
        username,
        password,
        nickname,
        roles,
        teams,
        department,
        jobTitle,
        mustChangePassword,
        validationError,
        status: 'pending',
      }
    })
    setRows(nextRows)
    setProcessed(0)
  }

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    const text = await file.text()
    parseCsvText(text)
    e.target.value = ''
  }

  const validRows = rows.filter((r) => !r.validationError)
  const invalidRows = rows.filter((r) => Boolean(r.validationError))
  const exceedsLimit = rows.length > maxRows

  const handleStartImport = async () => {
    if (exceedsLimit) {
      toast.error(t('users.csv.exceedsLimit', { max: maxRows }))
      return
    }
    if (validRows.length === 0) return

    cancelRef.current = false
    setRunning(true)
    setProcessed(0)

    const updated: ParsedUserRow[] = rows.map((r) => ({
      ...r,
      status: r.validationError ? 'failed' : 'pending',
      resultError: r.validationError,
    }))
    setRows([...updated])

    let succeeded = 0
    let failed = invalidRows.length

    const teamLookup = new Map<string, string>()
    if (updated.some((r) => !r.validationError && r.teams.length > 0)) {
      try {
        for (let page = 1; page <= 20; page++) {
          const res = await adminAPI.listTeamsPaged({ page, pageSize: 100 })
          for (const tm of res.items) {
            teamLookup.set(tm.teamId, tm.teamId)
            if (tm.slug) {
              const slugKey = tm.slug.trim().replace(/^\/+/, '').toLowerCase()
              if (slugKey) {
                teamLookup.set(slugKey, tm.teamId)
                teamLookup.set(`/${slugKey}`, tm.teamId)
              }
            }
            if (tm.name) {
              const nameKey = tm.name.trim().toLowerCase()
              if (nameKey && !teamLookup.has(nameKey)) {
                teamLookup.set(nameKey, tm.teamId)
              }
            }
          }
          if (!res.page?.hasMore || res.items.length < 100) break
        }
      } catch {
        // Fallback: pass raw IDs and let backend validate
      }
    }

    const limit = pLimit(5)
    let doneCount = 0

    await Promise.all(
      updated.map((row, i) =>
        limit(async () => {
          if (cancelRef.current) return
          if (row.validationError) {
            doneCount++
            setProcessed(doneCount)
            return
          }
          try {
            const resolvedTeamIds = row.teams.map((tok) => {
              const lower = tok.toLowerCase()
              const stripped = lower.replace(/^\/+/, '')
              return teamLookup.get(tok) ?? teamLookup.get(lower) ?? teamLookup.get(stripped) ?? tok
            })
            await adminAPI.adminCreateUser({
              email: row.email,
              username: row.username,
              password: row.password,
              nickname: row.nickname || undefined,
              roles: row.roles.length > 0 ? row.roles : undefined,
              teamIds: resolvedTeamIds.length > 0 ? resolvedTeamIds : undefined,
              department: row.department || undefined,
              jobTitle: row.jobTitle || undefined,
              mustChangePassword: row.mustChangePassword,
            })
            updated[i] = { ...row, status: 'success', resultError: undefined }
            succeeded++
          } catch (err) {
            updated[i] = { ...row, status: 'failed', resultError: parseAdminError(err).message }
            failed++
          }
          doneCount++
          setRows([...updated])
          setProcessed(doneCount)
        }),
      ),
    )

    setRunning(false)
    onCompleted()
    if (failed > 0) {
      toast.warning(t('users.csv.summaryToast', { succeeded, failed }))
    } else {
      toast.success(t('users.csv.summaryToast', { succeeded, failed }))
    }
  }

  const failedRows = rows.filter((r) => r.status === 'failed')

  const handleExportFailed = () => {
    const csv = Papa.unparse(
      failedRows.map((r) => ({
        email: r.email,
        username: r.username,
        password: '***',
        nickname: r.nickname,
        roles: r.roles.join(';'),
        teams: r.teams.join(';'),
        department: r.department,
        jobTitle: r.jobTitle,
        error: r.resultError || r.validationError || '',
      })),
    )
    triggerTextDownload('kanri-users-import-failed.csv', csv)
  }

  const handleDialogOpenChange = (nextOpen: boolean) => {
    if (running) return
    if (!nextOpen) {
      setRawCsv('')
      setRows([])
      setProcessed(0)
    }
    onOpenChange(nextOpen)
  }

  return (
    <Dialog open={open} onOpenChange={handleDialogOpenChange}>
      <DialogContent className='flex max-h-[85vh] flex-col sm:max-w-2xl' data-testid='csv-import-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            <FileSpreadsheet className='size-5 text-primary' />
            <span>{t('users.csv.title')}</span>
          </DialogTitle>
          <DialogDescription>
            {t('users.csv.desc', { max: maxRows })}
          </DialogDescription>
        </DialogHeader>

        <div className='flex-1 space-y-4 overflow-y-auto pr-1'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='flex items-center gap-2'>
              <label className='inline-flex cursor-pointer items-center gap-1.5 rounded-md border px-3 py-1.5 text-xs font-medium hover:bg-muted'>
                <Upload className='size-3.5' />
                <span>{t('users.csv.uploadFile')}</span>
                <input
                  type='file'
                  accept='.csv,text/csv'
                  className='hidden'
                  onChange={(e) => void handleFileChange(e)}
                  disabled={running}
                />
              </label>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => triggerTextDownload('kanri-users-template.csv', SAMPLE_CSV)}
              >
                <Download className='mr-1.5 size-3.5' />
                {t('users.csv.downloadTemplate')}
              </Button>
            </div>
            <Badge variant='outline' className='font-mono text-xs'>
              {t('users.csv.limitBadge', { count: rows.length, max: maxRows })}
            </Badge>
          </div>

          <div
            className={`space-y-1.5 rounded-lg border border-dashed p-2.5 transition-colors ${
              csvDragActive ? 'border-primary bg-primary/5' : 'border-transparent p-0'
            }`}
            data-testid='csv-drop-zone'
            {...csvDropHandlers}
          >
            <Label>{t('users.csv.pasteLabel')}</Label>
            <Textarea
              value={rawCsv}
              onChange={(e) => parseCsvText(e.target.value)}
              rows={4}
              placeholder={SAMPLE_CSV}
              className='font-mono text-xs'
              disabled={running}
              data-testid='csv-import-textarea'
            />
            <p className='text-[11px] text-muted-foreground'>{t('users.csv.dropHint')}</p>
          </div>

          {exceedsLimit && (
            <div className='rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
              {t('users.csv.exceedsLimit', { max: maxRows })}
            </div>
          )}

          {rows.length > 0 && (
            <div className='space-y-2'>
              <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
                <div className='flex items-center gap-2'>
                  <Badge variant='secondary'>
                    {t('users.csv.validCount', { count: validRows.length })}
                  </Badge>
                  {invalidRows.length > 0 && (
                    <Badge variant='destructive'>
                      {t('users.csv.invalidCount', { count: invalidRows.length })}
                    </Badge>
                  )}
                  {processed > 0 && (
                    <span className='text-muted-foreground'>
                      {processed} / {rows.length}
                    </span>
                  )}
                </div>
                {failedRows.length > 0 && !running && (
                  <Button size='sm' variant='outline' onClick={handleExportFailed}>
                    <Download className='mr-1.5 size-3.5' />
                    {t('users.csv.exportFailed', { count: failedRows.length })}
                  </Button>
                )}
              </div>

              {running && (
                <div className='h-2 w-full overflow-hidden rounded-full bg-muted'>
                  <div
                    className='h-full bg-primary transition-all'
                    style={{ width: `${Math.round((processed / Math.max(rows.length, 1)) * 100)}%` }}
                  />
                </div>
              )}

              <div className='max-h-56 overflow-y-auto rounded-md border'>
                <table className='w-full text-left text-xs'>
                  <thead className='sticky top-0 border-b bg-muted/60'>
                    <tr>
                      <th className='px-2 py-1.5'>#</th>
                      <th className='px-2 py-1.5'>{t('users.email')}</th>
                      <th className='px-2 py-1.5'>{t('users.username')}</th>
                      <th className='px-2 py-1.5'>{t('users.roles')}</th>
                      <th className='px-2 py-1.5'>{t('common.status')}</th>
                    </tr>
                  </thead>
                  <tbody className='divide-y'>
                    {rows.slice(0, 100).map((r) => (
                      <tr key={r.rowNum}>
                        <td className='px-2 py-1.5 font-mono text-muted-foreground'>{r.rowNum}</td>
                        <td className='px-2 py-1.5'>{r.email || '—'}</td>
                        <td className='px-2 py-1.5 font-mono'>{r.username || '—'}</td>
                        <td className='px-2 py-1.5'>{r.roles.join(', ') || '—'}</td>
                        <td className='px-2 py-1.5'>
                          {r.status === 'success' ? (
                            <span className='inline-flex items-center gap-1 text-emerald-600'>
                              <CheckCircle2 className='size-3.5' />
                              {t('common.success')}
                            </span>
                          ) : r.status === 'failed' || r.validationError ? (
                            <span
                              className='inline-flex items-start gap-1 text-destructive'
                              title={r.resultError || r.validationError}
                            >
                              <XCircle className='mt-0.5 size-3.5 shrink-0' />
                              <span className='break-words'>{r.resultError || r.validationError}</span>
                            </span>
                          ) : (
                            <span className='text-muted-foreground'>{t('users.csv.ready')}</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>

        <DialogFooter>
          {running ? (
            <Button
              type='button'
              variant='destructive'
              onClick={() => {
                cancelRef.current = true
              }}
            >
              {t('common.cancel')}
            </Button>
          ) : (
            <Button type='button' variant='outline' onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
          )}
          <Button
            type='button'
            disabled={running || validRows.length === 0 || exceedsLimit}
            onClick={() => void handleStartImport()}
            data-testid='csv-import-start-btn'
          >
            {running && <Loader2 className='mr-1.5 size-4 animate-spin' />}
            {running
              ? t('users.csv.importing', { done: processed, total: rows.length })
              : t('users.csv.startImport', { count: validRows.length })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
