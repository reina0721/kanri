import type { AttachmentCandidate } from '@kanri/contracts-sdk'
import { useTranslation } from 'react-i18next'

interface Props {
  items: AttachmentCandidate[]
  selected: string[]
  onChange: (ids: string[]) => void
  allowAdd: boolean
  requireDownload: boolean
}

export function ShareAttachmentPicker({
  items,
  selected,
  onChange,
  requireDownload,
  allowAdd,
}: Props) {
  const { t } = useTranslation('kanri')
  const missing = selected.filter(
    (id) => !items.some((item) => item.nodeId === id),
  )
  const choices = [
    ...items,
    ...missing.map((nodeId) => ({
      nodeId,
      name: t('share.attachmentUnavailable'),
      canDownload: false,
    })),
  ]
  return (
    <fieldset className="min-w-0 space-y-1 text-xs">
      <legend className="mb-1 font-medium">{t('share.attachments')}</legend>
      {choices.map((item) => {
        const checked = selected.includes(item.nodeId)
        return (
          <label key={item.nodeId} className="flex min-w-0 items-center gap-2">
            <input
              type="checkbox"
              className="shrink-0"
              checked={checked}
              disabled={
                !checked &&
                (!allowAdd || (requireDownload && !item.canDownload))
              }
              onChange={() =>
                onChange(
                  checked
                    ? selected.filter((id) => id !== item.nodeId)
                    : [...selected, item.nodeId],
                )
              }
            />
            <span className="min-w-0 truncate" title={item.name}>
              {item.name}
            </span>
          </label>
        )
      })}
    </fieldset>
  )
}
