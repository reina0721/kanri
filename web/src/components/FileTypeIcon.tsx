import { classifyFileTaxonomy, type FileCategory } from '@/lib/fileTaxonomy'
import { cn } from '@/lib/utils'
import {
  BookOpen,
  File,
  FileArchive,
  FileAudio,
  FileCode2,
  FileJson2,
  FileSpreadsheet,
  FileText,
  FileType2,
  FileVideo,
  Image as ImageIcon,
  Mail,
  Presentation,
  ShieldCheck,
  Table2,
} from 'lucide-react'

interface FileTypeIconProps {
  name: string
  mimeType?: string
  previewKind?: string
  className?: string
}

function renderIconForCategory(category: FileCategory, className: string) {
  switch (category) {
    case 'markdown':
      return <FileText className={className} />
    case 'bitable':
      return <Table2 className={className} />
    case 'code':
      return <FileCode2 className={className} />
    case 'data_config':
      return <FileJson2 className={className} />
    case 'spreadsheet':
      return <FileSpreadsheet className={className} />
    case 'pdf':
      return <FileType2 className={className} />
    case 'word':
      return <FileText className={className} />
    case 'presentation':
      return <Presentation className={className} />
    case 'image':
      return <ImageIcon className={className} />
    case 'audio':
      return <FileAudio className={className} />
    case 'video':
      return <FileVideo className={className} />
    case 'archive':
      return <FileArchive className={className} />
    case 'email':
      return <Mail className={className} />
    case 'ebook':
      return <BookOpen className={className} />
    case 'ignore_rules':
      return <ShieldCheck className={className} />
    case 'text':
      return <FileText className={className} />
    default:
      return <File className={className} />
  }
}

export function FileTypeIcon({ name, mimeType, previewKind, className }: FileTypeIconProps) {
  const tax = classifyFileTaxonomy(name, mimeType, previewKind)
  return renderIconForCategory(tax.category, cn('size-4 shrink-0', tax.iconClass, className))
}

export function FileCategoryBadge({
  name,
  mimeType,
  previewKind,
  className,
}: FileTypeIconProps) {
  const tax = classifyFileTaxonomy(name, mimeType, previewKind)
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wide',
        tax.pillClass,
        className,
      )}
    >
      {tax.badge}
    </span>
  )
}
