'use client'

import './i18n'
import { useState } from 'react'
import { Link } from '@/lib/navigation'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  AlertTriangle,
  ArrowDownLeft,
  ArrowUpRight,
  Check,
  Copy,
  FileText,
  Fingerprint,
  Loader2,
  Tag,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { copyTextToClipboard, formatBytes, formatDateTime } from '@/lib/utils'
import { listNodeBacklinks, listNodeOutgoingLinks } from './api'
import { getNodeVersionNo, type SpaceNode } from './types'

export interface BacklinksAndPropertiesPanelProps {
  spaceId: string
  node: SpaceNode
}

export function BacklinksAndPropertiesPanel({ spaceId, node }: BacklinksAndPropertiesPanelProps) {
  const { t, i18n } = useTranslation('kanri')
  const [copiedSha, setCopiedSha] = useState(false)

  const backlinksQ = useQuery({
    queryKey: ['node-backlinks', spaceId, node.nodeId],
    queryFn: ({ signal }) => listNodeBacklinks(spaceId, node.nodeId, signal),
    enabled: Boolean(spaceId && node.nodeId),
    staleTime: 20_000,
    retry: false,
  })

  const outgoingQ = useQuery({
    queryKey: ['node-links', spaceId, node.nodeId],
    queryFn: ({ signal }) => listNodeOutgoingLinks(spaceId, node.nodeId, signal),
    enabled: Boolean(spaceId && node.nodeId),
    staleTime: 20_000,
    retry: false,
  })

  const backlinks = backlinksQ.data ?? []
  const outgoing = outgoingQ.data ?? []
  const versionNo = getNodeVersionNo(node)

  const handleCopySha = () => {
    if (!node.blobHash) return
    copyTextToClipboard(node.blobHash)
    setCopiedSha(true)
    toast.success(t('collabShell.sha256Copied'))
    window.setTimeout(() => setCopiedSha(false), 1800)
  }

  return (
    <div className="space-y-5 overflow-y-auto p-3.5 text-xs" data-testid="backlinks-properties-panel">
      {/* Incoming Backlinks */}
      <section className="space-y-2">
        <div className="flex items-center justify-between">
          <h3 className="flex items-center gap-1.5 font-semibold text-foreground">
            <ArrowDownLeft className="size-3.5 text-primary" />
            <span>{t('links.backlinksTitle')}</span>
          </h3>
          <span className="tabular-nums rounded-full bg-muted px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
            {backlinks.length}
          </span>
        </div>

        {backlinksQ.isLoading ? (
          <div className="flex items-center gap-1.5 py-3 text-muted-foreground">
            <Loader2 className="size-3.5 animate-spin" />
            <span>{t('common.loading')}</span>
          </div>
        ) : backlinks.length === 0 ? (
          <p className="rounded-lg border border-dashed px-3 py-4 text-center text-muted-foreground">
            {t('links.noBacklinks')}
          </p>
        ) : (
          <ul className="space-y-1">
            {backlinks.map((link) => (
              <li key={link.linkId}>
                <Link
                  href={`/s/${encodeURIComponent(link.spaceId)}/${encodeURIComponent(link.sourceNodeId)}`}
                  className="group flex flex-col gap-0.5 rounded-lg border border-transparent px-2.5 py-2 transition-colors hover:border-border hover:bg-muted/40"
                >
                  <span className="flex items-center gap-1.5 font-medium text-foreground group-hover:text-primary">
                    <FileText className="size-3.5 shrink-0 text-primary/80" />
                    <span className="truncate">
                      {link.sourceNodeName || link.sourcePath || link.sourceNodeId}
                    </span>
                  </span>
                  {link.sourcePath && (
                    <span className="truncate pl-5 text-[11px] text-muted-foreground">
                      {link.sourcePath}
                    </span>
                  )}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section>

      {/* Outgoing Links */}
      <section className="space-y-2 border-t pt-4">
        <div className="flex items-center justify-between">
          <h3 className="flex items-center gap-1.5 font-semibold text-foreground">
            <ArrowUpRight className="size-3.5 text-primary" />
            <span>{t('collabShell.outgoingLinksTitle')}</span>
          </h3>
          <span className="tabular-nums rounded-full bg-muted px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
            {outgoing.length}
          </span>
        </div>

        {outgoingQ.isLoading ? (
          <div className="flex items-center gap-1.5 py-3 text-muted-foreground">
            <Loader2 className="size-3.5 animate-spin" />
            <span>{t('common.loading')}</span>
          </div>
        ) : outgoing.length === 0 ? (
          <p className="rounded-lg border border-dashed px-3 py-4 text-center text-muted-foreground">
            {t('collabShell.noOutgoingLinks')}
          </p>
        ) : (
          <ul className="space-y-1">
            {outgoing.map((link) => {
              const targetSpace = link.targetSpaceId || link.spaceId || spaceId
              const label = link.targetNodeName || link.displayText || link.rawTarget
              return (
                <li key={link.linkId}>
                  {link.broken || !link.targetNodeId ? (
                    <div className="flex items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/8 px-2.5 py-2">
                      <span className="flex min-w-0 items-center gap-1.5 text-amber-900 dark:text-amber-200">
                        <AlertTriangle className="size-3.5 shrink-0" />
                        <span className="truncate">{label}</span>
                      </span>
                      <span className="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:text-amber-300">
                        {t('collabShell.brokenLinkBadge')}
                      </span>
                    </div>
                  ) : (
                    <Link
                      href={`/s/${encodeURIComponent(targetSpace)}/${encodeURIComponent(link.targetNodeId)}`}
                      className="group flex items-center gap-1.5 rounded-lg border border-transparent px-2.5 py-2 transition-colors hover:border-border hover:bg-muted/40"
                    >
                      <FileText className="size-3.5 shrink-0 text-primary/80" />
                      <span className="truncate font-medium text-foreground group-hover:text-primary">
                        {label}
                      </span>
                    </Link>
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </section>

      {/* Node Technical Passport */}
      <section className="space-y-2.5 border-t pt-4">
        <h3 className="flex items-center gap-1.5 font-semibold text-foreground">
          <Fingerprint className="size-3.5 text-primary" />
          <span>{t('collabShell.passportTitle')}</span>
        </h3>

        <dl className="space-y-2 rounded-xl border bg-muted/20 p-3">
          <div className="flex items-center justify-between gap-2">
            <dt className="text-muted-foreground">{t('collabShell.mimeLabel')}</dt>
            <dd className="truncate font-mono text-[11px] text-foreground">
              {node.mimeType || node.kind}
            </dd>
          </div>
          {node.kind === 'file' && (
            <div className="flex items-center justify-between gap-2">
              <dt className="text-muted-foreground">{t('collabShell.sizeLabel')}</dt>
              <dd className="tabular-nums font-medium text-foreground">
                {formatBytes(node.sizeBytes)}
              </dd>
            </div>
          )}
          {versionNo !== undefined && (
            <div className="flex items-center justify-between gap-2">
              <dt className="text-muted-foreground">{t('collabShell.versionLabel')}</dt>
              <dd className="tabular-nums font-medium text-foreground">v{versionNo}</dd>
            </div>
          )}
          <div className="flex items-center justify-between gap-2">
            <dt className="text-muted-foreground">{t('collabShell.nodeIdLabel')}</dt>
            <dd className="max-w-[180px] truncate font-mono text-[11px] text-muted-foreground">
              {node.nodeId}
            </dd>
          </div>
          {node.createdAt && (
            <div className="flex items-center justify-between gap-2">
              <dt className="text-muted-foreground">{t('collabShell.createdAtLabel')}</dt>
              <dd className="tabular-nums text-foreground">
                {formatDateTime(node.createdAt, i18n.language)}
              </dd>
            </div>
          )}
          {node.updatedAt && (
            <div className="flex items-center justify-between gap-2">
              <dt className="text-muted-foreground">{t('collabShell.updatedAtLabel')}</dt>
              <dd className="tabular-nums text-foreground">
                {formatDateTime(node.updatedAt, i18n.language)}
              </dd>
            </div>
          )}

          {node.blobHash && (
            <div className="space-y-1 border-t border-border/60 pt-2">
              <div className="flex items-center justify-between gap-2">
                <dt className="text-muted-foreground">{t('collabShell.sha256Label')}</dt>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 gap-1 px-1.5 text-[11px]"
                  onClick={handleCopySha}
                  data-testid="passport-copy-sha256"
                >
                  {copiedSha ? (
                    <Check className="size-3 text-emerald-600" />
                  ) : (
                    <Copy className="size-3" />
                  )}
                  <span>{copiedSha ? t('common.copied') : t('collabShell.copySha256')}</span>
                </Button>
              </div>
              <dd className="break-all rounded bg-background px-2 py-1 font-mono text-[10px] text-muted-foreground">
                {node.blobHash}
              </dd>
            </div>
          )}

          {node.tags && node.tags.length > 0 && (
            <div className="space-y-1 border-t border-border/60 pt-2">
              <dt className="flex items-center gap-1 text-muted-foreground">
                <Tag className="size-3" />
                <span>{t('viewer.tagsLabel')}</span>
              </dt>
              <dd className="flex flex-wrap gap-1">
                {node.tags.map((tg) => (
                  <span
                    key={tg}
                    className="rounded-full bg-secondary px-2 py-0.5 text-[11px] text-secondary-foreground"
                  >
                    {tg}
                  </span>
                ))}
              </dd>
            </div>
          )}
        </dl>
      </section>
    </div>
  )
}
