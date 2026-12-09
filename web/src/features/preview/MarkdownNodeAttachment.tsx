import { WatermarkShield } from '@/components/WatermarkShield'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { resolveApiUrl } from '@/lib/api/client'
import type { ShareAccessPayload } from '@/lib/api/types'
import { isImageFile, isPdfFile } from '@/lib/capabilities'
import type { NodeReference } from '@/lib/nodeUri'
import { useSessionStore } from '@/stores/session'
import { Paperclip } from 'lucide-react'
import { useContext, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { MarkdownImage } from './MarkdownImage'
import { MarkdownPdfEmbed } from './MarkdownPdfEmbed'
import {
  SharedAttachmentContext,
  workspaceAttachment,
  type AttachmentAccess,
} from './nodeAttachmentContext'

interface Props extends NodeReference {
  embed?: boolean
  label: ReactNode
  width?: number | string
}

export function MarkdownNodeAttachment(props: Props) {
  const share = useContext(SharedAttachmentContext)
  const account = useSessionStore((s) => s.profile?.accountId)
  const path = `/s/${props.spaceId}/node/${props.nodeId}`
  if (!props.embed && !share)
    return (
      <Link className="inline-flex items-center gap-1" to={path}>
        <Paperclip size={14} />
        {props.label}
      </Link>
    )
  return <ResolvedAttachment key={`${account ?? ''}:${path}`} {...props} />
}

function ResolvedAttachment({ spaceId, nodeId, embed, label, width }: Props) {
  const share = useContext(SharedAttachmentContext)
  const parent = useWatermarkProtection()
  const { t } = useTranslation('kanri')
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<{
    access?: AttachmentAccess
    shared?: ShareAccessPayload
    failed?: boolean
  }>()
  useEffect(() => {
    let current = true
    const ref = { spaceId, nodeId }
    const request = share
      ? share
          .load(ref)
          .then((s) => ({
            access: { ...s, canDownload: Boolean(s.downloadUrl) },
            shared: s,
          }))
      : workspaceAttachment(ref).then((access) => ({ access }))
    setResult(undefined)
    request
      .then((value) => {
        if (current) setResult(value)
      })
      .catch(() => {
        if (current) setResult({ failed: true })
      })
    return () => {
      current = false
    }
  }, [spaceId, nodeId, share, attempt])
  if (!result)
    return (
      <span role="status">
        {label} · {t('common.loading')}
      </span>
    )
  if (!result.access)
    return (
      <span>
        {label} · {t('share.attachmentUnavailable')}{' '}
        <button type="button" onClick={() => setAttempt((n) => n + 1)}>
          {t('upload.retry')}
        </button>
      </span>
    )
  const item = result.access
  const preview = item.previewUrl && resolveApiUrl(item.previewUrl)
  const name = typeof label === 'string' && label ? label : item.name
  const iconLabel = (
    <>
      <Paperclip size={14} aria-hidden />
      {label || item.name}
    </>
  )
  let content: ReactNode
  if (
    preview &&
    embed &&
    (item.previewKind
      ? item.previewKind === 'pdf'
      : isPdfFile(item.name, item.mimeType))
  ) {
    content = <MarkdownPdfEmbed src={preview} alt={name} width={width} />
  } else if (
    preview &&
    embed &&
    (item.previewKind
      ? item.previewKind === 'image'
      : isImageFile(item.name, item.mimeType))
  ) {
    content = (
      <MarkdownImage
        src={preview}
        alt={name}
        width={width}
        onError={() => setResult({ failed: true })}
      />
    )
  } else if (!share) {
    content = (
      <Link
        className="inline-flex items-center gap-1"
        to={`/s/${spaceId}/node/${nodeId}`}
      >
        {iconLabel}
      </Link>
    )
  } else if (result.shared) {
    const payload = result.shared
    content = (
      <button
        type="button"
        className="inline-flex items-center gap-1 underline"
        onClick={() => share.open(payload)}
      >
        {iconLabel}
      </button>
    )
  } else {
    content = (
      <span className="inline-flex items-center gap-1">
        {iconLabel} · {t('viewer.binaryPreviewHint')}
      </span>
    )
  }
  const watermarkEnabled = Boolean(item.watermarkEnabled || parent.active)
  const disableDownload = parent.disableDownload || !item.canDownload
  const watermarkText = item.watermarkText || parent.watermarkText
  if (
    watermarkEnabled === parent.active &&
    disableDownload === parent.disableDownload &&
    watermarkText === parent.watermarkText
  ) {
    return content
  }
  return (
    <WatermarkShield
      compact
      enabled={watermarkEnabled}
      disableDownload={disableDownload}
      watermarkText={watermarkText}
    >
      {content}
    </WatermarkShield>
  )
}
