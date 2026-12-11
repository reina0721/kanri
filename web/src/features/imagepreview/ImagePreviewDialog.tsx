import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { WatermarkShield } from '@/components/WatermarkShield'
import { ImageLightbox, type LightboxGalleryItem } from '@/features/preview/ImageLightbox'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { createHotkeyDefinition } from '@/lib/shortcuts/shortcutCatalog'
import { useDialogsStore } from '@/stores/dialogs'
import { HotKeyDefinition, useHotKeysStore } from '@/stores/hotkeys'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

type Props = {
  src: string
  alt?: string
  protected?: boolean
  disableDownload?: boolean
  watermarkText?: string
  gallery?: LightboxGalleryItem[]
  initialIndex?: number
}

export function ImagePreviewDialog({
  src,
  alt,
  protected: isProtected = false,
  disableDownload = false,
  watermarkText,
  gallery,
  initialIndex,
}: Props) {
  const { t } = useTranslation('viewer')
  const closeDialog = useDialogsStore((s) => s.closeDialog)
  const registerHotkey = useHotKeysStore((s) => s.registerHotkey)
  const unregisterHotkey = useHotKeysStore((s) => s.unregisterHotkey)
  const open = useDialogsStore((s) => s.dialogType === DIALOG_IMAGE_PREVIEW)

  useEffect(() => {
    if (!open) return
    const cancelHotkey: HotKeyDefinition = createHotkeyDefinition(
      'dialog.close',
      () => closeDialog(),
    )
    registerHotkey(cancelHotkey)
    return () => {
      unregisterHotkey(cancelHotkey)
    }
  }, [open, registerHotkey, unregisterHotkey, closeDialog])

  return (
    <Dialog open={open} onOpenChange={(isOpen) => !isOpen && closeDialog()}>
      <DialogContent
        className="max-w-[92vw] w-[min(92vw,1080px)] p-4"
        onEscapeKeyDown={(e: KeyboardEvent) => {
          e.preventDefault()
        }}
      >
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-baseline gap-2 pr-6">
            <span className="truncate">{alt ?? ''}</span>
            {!disableDownload && (
              <a
                href={src}
                target="_blank"
                rel="noreferrer noopener"
                className="text-muted-foreground hover:text-foreground ml-auto text-sm underline"
                onClick={(e) => e.stopPropagation()}
              >
                {t('imagePreview.openInNewTab')}
              </a>
            )}
          </DialogTitle>
        </DialogHeader>

        <WatermarkShield
          enabled={isProtected}
          disableDownload={disableDownload}
          watermarkText={watermarkText}
          compact
        >
          <ImageLightbox
            src={src}
            alt={alt}
            gallery={gallery}
            initialIndex={initialIndex}
            allowFullscreen={false}
          />
        </WatermarkShield>
      </DialogContent>
    </Dialog>
  )
}
