import {
  BookOpen,
  File,
  FileArchive,
  FileAudio,
  FileCode2,
  FileImage,
  FileSpreadsheet,
  FileText,
  FileVideo,
  Folder,
  FolderOpen,
  GitFork,
  ListChecks,
  Mail,
  PenTool,
  Presentation,
  Table2,
} from 'lucide-react'
import { cn } from '@/lib/utils'

export type SuiteKind =
  | 'folder'
  | 'doc'
  | 'form'
  | 'bitable'
  | 'sheet'
  | 'whiteboard'
  | 'mindnote'
  | 'office-word'
  | 'office-sheet'
  | 'presentation'
  | 'pdf'
  | 'image'
  | 'video'
  | 'audio'
  | 'archive'
  | 'email'
  | 'epub'
  | 'code'
  | 'file'

export function inferSuiteKind(name: string, kind?: string, mimeType?: string): SuiteKind {
  if (kind === 'folder') return 'folder'
  const lower = (name || '').toLowerCase()
  const mime = (mimeType || '').toLowerCase()

  if (lower.endsWith('.kform') || mime.includes('kanri.form')) return 'form'
  if (lower.endsWith('.kbase') || mime.includes('kanri.bitable')) return 'bitable'
  if (lower.endsWith('.ksheet') || mime.includes('kanri.sheet')) return 'sheet'
  if (lower.endsWith('.kboard') || lower.endsWith('.excalidraw') || mime.includes('kanri.whiteboard')) {
    return 'whiteboard'
  }
  if (lower.endsWith('.kmind') || mime.includes('kanri.mindnote')) return 'mindnote'

  if (/\.(md|markdown|kdoc)$/.test(lower) || mime === 'text/markdown') {
    return 'doc'
  }

  if (/\.(docx|docm|dotx|doc|odt|rtf|wps)$/.test(lower)) {
    return 'office-word'
  }
  if (/\.(xlsx|xlsm|xltx|xls|ods|et)$/.test(lower)) {
    return 'office-sheet'
  }
  if (/\.(pptx|pptm|ppsx|potx|ppt|odp|dps|kslides)$/.test(lower)) {
    return 'presentation'
  }

  if (lower.endsWith('.pdf') || mime === 'application/pdf') return 'pdf'
  if (/\.(eml|msg)$/.test(lower) || mime === 'message/rfc822') return 'email'
  if (lower.endsWith('.epub') || mime === 'application/epub+zip') return 'epub'
  if (mime.startsWith('image/') || /\.(png|jpe?g|gif|webp|svg|avif|bmp|ico|tiff?|heic)$/.test(lower)) {
    return 'image'
  }
  if (mime.startsWith('video/') || /\.(mp4|webm|mov|mkv|avi|m4v)$/.test(lower)) return 'video'
  if (mime.startsWith('audio/') || /\.(mp3|wav|ogg|flac|m4a|aac|opus)$/.test(lower)) return 'audio'
  if (/\.(zip|tar|gz|7z|rar|bz2|xz)$/.test(lower)) return 'archive'
  if (
    /\.(ts|tsx|js|jsx|mjs|cjs|go|py|rs|java|c|cpp|h|hpp|cs|rb|php|json|yaml|yml|toml|ini|conf|sql|html|htm|css|scss|sh|bash|zsh|xml|csv|tsv|log|txt|diff|patch|kanriignore|gitignore|dockerignore|env)$/.test(
      lower,
    ) ||
    lower === 'dockerfile' ||
    lower === 'makefile' ||
    mime.startsWith('text/')
  ) {
    return 'code'
  }
  return 'file'
}

export function stripSuiteExtension(name?: string | null): string {
  return (name ?? '').replace(/\.(kdoc|kform|kbase|ksheet|kboard|kmind|kslides)$/i, '')
}

export function FileSuiteIcon({
  name,
  kind,
  mimeType,
  expanded = false,
  className,
}: {
  name: string
  kind?: string
  mimeType?: string
  expanded?: boolean
  className?: string
}) {
  const suite = inferSuiteKind(name, kind, mimeType)

  switch (suite) {
    case 'folder':
      return expanded ? (
        <FolderOpen className={cn('size-4 shrink-0 text-amber-500', className)} />
      ) : (
        <Folder className={cn('size-4 shrink-0 text-amber-500', className)} />
      )
    case 'doc':
      return <FileText className={cn('size-4 shrink-0 text-blue-500', className)} />
    case 'office-word':
      return <FileText className={cn('size-4 shrink-0 text-sky-600', className)} />
    case 'form':
      return <ListChecks className={cn('size-4 shrink-0 text-violet-500', className)} />
    case 'bitable':
      return <Table2 className={cn('size-4 shrink-0 text-indigo-500', className)} />
    case 'sheet':
    case 'office-sheet':
      return <FileSpreadsheet className={cn('size-4 shrink-0 text-emerald-600', className)} />
    case 'whiteboard':
      return <PenTool className={cn('size-4 shrink-0 text-pink-500', className)} />
    case 'mindnote':
      return <GitFork className={cn('size-4 shrink-0 text-cyan-600', className)} />
    case 'presentation':
      return <Presentation className={cn('size-4 shrink-0 text-orange-500', className)} />
    case 'pdf':
      return <FileText className={cn('size-4 shrink-0 text-red-500', className)} />
    case 'email':
      return <Mail className={cn('size-4 shrink-0 text-amber-600', className)} />
    case 'epub':
      return <BookOpen className={cn('size-4 shrink-0 text-teal-600', className)} />
    case 'image':
      return <FileImage className={cn('size-4 shrink-0 text-teal-500', className)} />
    case 'video':
      return <FileVideo className={cn('size-4 shrink-0 text-purple-500', className)} />
    case 'audio':
      return <FileAudio className={cn('size-4 shrink-0 text-sky-500', className)} />
    case 'archive':
      return <FileArchive className={cn('size-4 shrink-0 text-yellow-600', className)} />
    case 'code':
      return <FileCode2 className={cn('size-4 shrink-0 text-slate-500', className)} />
    default:
      return <File className={cn('size-4 shrink-0 text-muted-foreground', className)} />
  }
}
