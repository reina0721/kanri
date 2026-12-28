'use client'

import {
  Download,
  FileCode2,
  FileText,
  FileUp,
  Presentation,
  Printer,
} from 'lucide-react'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  convertDocxArrayBufferToMarkdown,
  downloadMarkdownAsDocx,
  exportPureMarkdown,
  exportStandaloneHtml,
  printOrExportPdf,
} from '../utils/exportInterop'

export interface ExportAndPresentationMenuProps {
  filename: string
  title: string
  markdown: string
  canEdit: boolean
  contentElementRef: React.RefObject<HTMLDivElement | null>
  onOpenPresentation: () => void
  onImportMarkdown: (importedMarkdown: string) => void
  onUploadDocxImage?: (file: File) => Promise<string | null>
}

export function ExportAndPresentationMenu({
  filename,
  title,
  markdown,
  canEdit,
  contentElementRef,
  onOpenPresentation,
  onImportMarkdown,
  onUploadDocxImage,
}: ExportAndPresentationMenuProps) {
  const { t } = useTranslation('kanri')
  const docxInputRef = useRef<HTMLInputElement | null>(null)

  const handleImportDocx = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const toastId = toast.loading(t('cloudDocs.export.importingToast'))
    try {
      const buf = await file.arrayBuffer()
      const converted = await convertDocxArrayBufferToMarkdown(buf, {
        uploadImage: onUploadDocxImage,
      })
      onImportMarkdown(converted)
      toast.success(t('cloudDocs.export.importedToast', { name: file.name }), { id: toastId })
    } catch {
      toast.error(t('cloudDocs.export.importError'), { id: toastId })
    }
  }

  return (
    <>
      <input
        ref={docxInputRef}
        type="file"
        accept=".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
        className="hidden"
        onChange={(e) => void handleImportDocx(e)}
      />

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-8 gap-1.5 px-2.5 text-xs"
            data-testid="cloud-doc-export-menu-trigger"
          >
            <Download className="size-3.5" />
            <span className="hidden md:inline">{t('cloudDocs.export.menu')}</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56">
          <DropdownMenuItem onClick={onOpenPresentation} className="gap-2 text-xs">
            <Presentation className="size-3.5 text-primary" />
            <span>{t('cloudDocs.export.present')}</span>
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem
            onClick={() => {
              const out = exportPureMarkdown(filename, markdown)
              toast.success(t('cloudDocs.export.exportSuccess', { name: out }))
            }}
            className="gap-2 text-xs"
          >
            <FileText className="size-3.5" />
            <span>{t('cloudDocs.export.exportMd')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={async () => {
              const out = await downloadMarkdownAsDocx(filename, markdown, title)
              toast.success(t('cloudDocs.export.exportSuccess', { name: out }))
            }}
            className="gap-2 text-xs"
          >
            <FileText className="size-3.5 text-blue-600" />
            <span>{t('cloudDocs.export.exportDocx')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              const out = exportStandaloneHtml(filename, title, contentElementRef.current, markdown)
              toast.success(t('cloudDocs.export.exportSuccess', { name: out }))
            }}
            className="gap-2 text-xs"
          >
            <FileCode2 className="size-3.5" />
            <span>{t('cloudDocs.export.exportHtml')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => printOrExportPdf()} className="gap-2 text-xs">
            <Printer className="size-3.5" />
            <span>{t('cloudDocs.export.exportPdf')}</span>
          </DropdownMenuItem>
          {canEdit && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onClick={() => docxInputRef.current?.click()}
                className="gap-2 text-xs"
              >
                <FileUp className="size-3.5 text-emerald-600" />
                <span>{t('cloudDocs.export.importDocx')}</span>
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}
