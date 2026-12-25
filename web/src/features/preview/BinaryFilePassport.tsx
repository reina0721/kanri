import { FileCategoryBadge, FileTypeIcon } from '@/components/FileTypeIcon'
import { Button } from '@kanri/design-system/office'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { copyTextToClipboard } from '@/lib/clipboard'
import { formatBytes } from '@/lib/config'
import { formatDateTime } from '@/lib/dateLocale'
import { Check, Copy, Download, ShieldAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface BinaryFilePassportProps {
  node: SpaceNode
  mimeType: string
  hintText: string
  canDownload: boolean
  onDownload?: () => void
  policyBlocked?: boolean
}

export function BinaryFilePassport({
  node,
  mimeType,
  hintText,
  canDownload,
  onDownload,
  policyBlocked = false,
}: BinaryFilePassportProps) {
  const { t, i18n } = useTranslation('kanri')
  const [copiedHash, setCopiedHash] = useState(false)

  const handleCopyHash = async () => {
    if (!node.blobHash) return
    const ok = await copyTextToClipboard(node.blobHash)
    if (ok) {
      setCopiedHash(true)
      toast.success(t('common.copied'))
      window.setTimeout(() => setCopiedHash(false), 1800)
    }
  }

  return (
    <div
      className="mx-auto max-w-3xl rounded-2xl border border-border/70 bg-card/60 p-6 sm:p-8"
      data-testid="binary-file-passport"
    >
      <div className="flex flex-col gap-5 sm:flex-row sm:items-start">
        <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-2xl border border-border/70 bg-muted/40">
          {policyBlocked ? (
            <ShieldAlert className="size-8 text-amber-500" />
          ) : (
            <FileTypeIcon
              name={node.name}
              mimeType={mimeType}
              previewKind={node.previewKind}
              className="size-8"
            />
          )}
        </div>
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="break-all text-lg font-semibold text-foreground">{node.name}</h2>
            <FileCategoryBadge
              name={node.name}
              mimeType={mimeType}
              previewKind={node.previewKind}
            />
          </div>
          <p className="text-sm leading-relaxed text-muted-foreground">{hintText}</p>
          {canDownload && onDownload && (
            <div className="pt-2">
              <Button size="sm" onClick={onDownload} className="gap-1.5">
                <Download className="size-4" />
                <span>{t('viewer.download')}</span>
              </Button>
            </div>
          )}
        </div>
      </div>

      <dl className="mt-6 grid grid-cols-1 gap-3 border-t border-border/60 pt-5 text-xs sm:grid-cols-2">
        <div className="rounded-lg bg-muted/35 px-3 py-2.5">
          <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoMime')}</dt>
          <dd className="mt-0.5 break-all font-mono font-medium text-foreground">
            {mimeType || 'application/octet-stream'}
          </dd>
        </div>
        <div className="rounded-lg bg-muted/35 px-3 py-2.5">
          <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoSize')}</dt>
          <dd className="mt-0.5 font-mono font-medium tabular-nums text-foreground">
            {node.sizeBytes !== undefined ? formatBytes(node.sizeBytes) : '—'}
          </dd>
        </div>
        <div className="rounded-lg bg-muted/35 px-3 py-2.5">
          <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoVersion')}</dt>
          <dd className="mt-0.5 font-mono font-medium tabular-nums text-foreground">
            {node.currentVersionNo ? `v${node.currentVersionNo}` : 'v1'}
          </dd>
        </div>
        <div className="rounded-lg bg-muted/35 px-3 py-2.5">
          <dt className="text-[11px] text-muted-foreground">{t('folder.updatedCol')}</dt>
          <dd className="mt-0.5 font-medium text-foreground">
            {node.updatedAt ? formatDateTime(node.updatedAt, i18n.language) : '—'}
          </dd>
        </div>
        {node.blobHash && (
          <div className="rounded-lg bg-muted/35 px-3 py-2.5 sm:col-span-2">
            <div className="flex items-center justify-between gap-2">
              <dt className="text-[11px] text-muted-foreground">SHA-256</dt>
              <button
                type="button"
                onClick={() => void handleCopyHash()}
                className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
              >
                {copiedHash ? <Check className="size-3" /> : <Copy className="size-3" />}
                <span>{copiedHash ? t('common.copied') : t('common.copy')}</span>
              </button>
            </div>
            <dd className="mt-0.5 break-all font-mono text-[11px] text-foreground/85">
              {node.blobHash}
            </dd>
          </div>
        )}
      </dl>
    </div>
  )
}
