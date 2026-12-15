import { inferBrowserMimeType } from '@/lib/capabilities'
import { extractDroppedEntries } from './uploadManager'
import { useCallback, useEffect, useRef, useState, type ClipboardEvent, type DragEvent } from 'react'

const GENERIC_CLIPBOARD_NAMES = new Set([
  '',
  'image.png',
  'image.jpg',
  'image.jpeg',
  'image.webp',
  'image.gif',
  'image.bmp',
  'blob',
  'clipboard.png',
  'pasted-image.png',
  'pasted_image.png',
])

const MIME_TO_EXT: Record<string, string> = {
  'image/png': 'png',
  'image/jpeg': 'jpg',
  'image/webp': 'webp',
  'image/gif': 'gif',
  'image/svg+xml': 'svg',
  'image/avif': 'avif',
  'application/pdf': 'pdf',
  'text/plain': 'txt',
  'text/markdown': 'md',
  'text/csv': 'csv',
  'application/json': 'json',
  'application/zip': 'zip',
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

export function formatSemanticClipboardFilename(file: File, index = 0, now = new Date()): File {
  const lowerName = (file.name || '').trim().toLowerCase()
  if (!GENERIC_CLIPBOARD_NAMES.has(lowerName)) {
    return file
  }
  const normalizedMime = (file.type || '').toLowerCase().split(';')[0]?.trim() || ''
  const ext =
    MIME_TO_EXT[normalizedMime] ||
    (lowerName.includes('.') ? lowerName.split('.').pop() : '') ||
    (normalizedMime.startsWith('image/') ? normalizedMime.slice('image/'.length).split('+')[0] : 'bin')
  const stamp = [
    now.getFullYear(),
    pad2(now.getMonth() + 1),
    pad2(now.getDate()),
    '-',
    pad2(now.getHours()),
    pad2(now.getMinutes()),
    pad2(now.getSeconds()),
  ].join('')
  const prefix = normalizedMime.startsWith('image/') || lowerName.startsWith('image') ? 'screenshot' : 'pasted-file'
  const suffix = index > 0 ? `-${index + 1}` : ''
  const nextName = `${prefix}-${stamp}${suffix}.${ext || 'bin'}`
  return new File([file], nextName, {
    type: file.type || inferBrowserMimeType(nextName, ''),
    lastModified: file.lastModified || now.getTime(),
  })
}

export function hasExternalFiles(dt: DataTransfer | null | undefined): boolean {
  if (!dt) return false
  if (dt.types && Array.from(dt.types).includes('Files')) {
    return true
  }
  return (dt.files?.length ?? 0) > 0
}

export function extractClipboardFiles(dt: DataTransfer | null | undefined): File[] {
  if (!dt) return []
  const raw: File[] = []
  if (dt.items && dt.items.length > 0) {
    for (const item of Array.from(dt.items)) {
      if (item.kind === 'file') {
        const f = item.getAsFile()
        if (f) raw.push(f)
      }
    }
  }
  if (raw.length === 0 && dt.files && dt.files.length > 0) {
    raw.push(...Array.from(dt.files))
  }
  const now = new Date()
  return raw.map((f, idx) => formatSemanticClipboardFilename(f, idx, now))
}

export async function extractDroppedFiles(
  dt: DataTransfer | null | undefined,
  maxFiles?: number,
): Promise<{ files: File[]; truncated: boolean }> {
  if (!dt) return { files: [], truncated: false }
  const entries = await extractDroppedEntries(dt)
  const flat = entries.map((entry) => entry.file)
  if (maxFiles && maxFiles > 0 && flat.length > maxFiles) {
    return { files: flat.slice(0, maxFiles), truncated: true }
  }
  return { files: flat, truncated: false }
}

export function isFileTypeAllowed(
  file: File,
  allowlist?: string[],
): boolean {
  if (!allowlist || allowlist.length === 0) return true
  const mime = (file.type || inferBrowserMimeType(file.name, '') || '')
    .toLowerCase()
    .split(';')[0]
    ?.trim()
  const lowerName = file.name.toLowerCase()
  for (const raw of allowlist) {
    const pat = raw.trim().toLowerCase()
    if (!pat) continue
    if (pat === '*' || pat === '*/*') return true
    if (pat.startsWith('.')) {
      if (lowerName.endsWith(pat)) return true
      continue
    }
    if (pat.endsWith('/*')) {
      if (mime && mime.startsWith(pat.slice(0, -1))) return true
      continue
    }
    if (mime && mime === pat) return true
  }
  return false
}

export type FileDropPasteRejectReason =
  | 'max_files'
  | 'file_too_large'
  | 'mime_not_allowed'

export interface UseFileDropPasteOptions {
  disabled?: boolean
  allowDrop?: boolean
  allowPaste?: boolean
  accept?: string[]
  maxFiles?: number
  maxFileSizeBytes?: number
  onFiles: (files: File[], meta: { source: 'drop' | 'paste'; clientX?: number; clientY?: number }) => void
  onReject?: (
    reason: FileDropPasteRejectReason,
    detail: { file?: File; maxFiles?: number; maxFileSizeBytes?: number },
  ) => void
}

export function useFileDropPaste({
  disabled = false,
  allowDrop = true,
  allowPaste = true,
  accept,
  maxFiles,
  maxFileSizeBytes,
  onFiles,
  onReject,
}: UseFileDropPasteOptions) {
  const [dragActive, setDragActive] = useState(false)
  const dragDepthRef = useRef(0)

  const resetDrag = useCallback(() => {
    dragDepthRef.current = 0
    setDragActive(false)
  }, [])

  useEffect(() => {
    const handleClear = () => resetDrag()
    window.addEventListener('blur', handleClear)
    window.addEventListener('dragend', handleClear)
    return () => {
      window.removeEventListener('blur', handleClear)
      window.removeEventListener('dragend', handleClear)
    }
  }, [resetDrag])

  const filterAndDispatch = useCallback(
    (
      incoming: File[],
      truncated: boolean,
      meta: { source: 'drop' | 'paste'; clientX?: number; clientY?: number },
    ) => {
      if (truncated && maxFiles) {
        onReject?.('max_files', { maxFiles })
      }
      let batch = incoming
      if (maxFiles && maxFiles > 0 && batch.length > maxFiles) {
        onReject?.('max_files', { maxFiles })
        batch = batch.slice(0, maxFiles)
      }
      const accepted: File[] = []
      for (const file of batch) {
        if (accept && accept.length > 0 && !isFileTypeAllowed(file, accept)) {
          onReject?.('mime_not_allowed', { file })
          continue
        }
        if (maxFileSizeBytes && Number.isFinite(maxFileSizeBytes) && file.size > maxFileSizeBytes) {
          onReject?.('file_too_large', { file, maxFileSizeBytes })
          continue
        }
        accepted.push(file)
      }
      if (accepted.length > 0) {
        onFiles(accepted, meta)
      }
    },
    [accept, maxFiles, maxFileSizeBytes, onFiles, onReject],
  )

  const onDragEnter = useCallback(
    (e: DragEvent) => {
      if (disabled || !allowDrop || !hasExternalFiles(e.dataTransfer)) return
      e.preventDefault()
      e.stopPropagation()
      dragDepthRef.current += 1
      setDragActive(true)
    },
    [disabled, allowDrop],
  )

  const onDragOver = useCallback(
    (e: DragEvent) => {
      if (disabled || !allowDrop || !hasExternalFiles(e.dataTransfer)) return
      e.preventDefault()
      e.stopPropagation()
      if (e.dataTransfer) {
        e.dataTransfer.dropEffect = 'copy'
      }
    },
    [disabled, allowDrop],
  )

  const onDragLeave = useCallback(
    (e: DragEvent) => {
      if (disabled || !allowDrop) return
      e.preventDefault()
      e.stopPropagation()
      dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
      if (dragDepthRef.current === 0) {
        setDragActive(false)
      }
    },
    [disabled, allowDrop],
  )

  const onDrop = useCallback(
    (e: DragEvent) => {
      resetDrag()
      if (disabled || !allowDrop || !hasExternalFiles(e.dataTransfer)) return
      e.preventDefault()
      e.stopPropagation()
      const clientX = e.clientX
      const clientY = e.clientY
      const dt = e.dataTransfer
      void extractDroppedFiles(dt, maxFiles).then(({ files, truncated }) => {
        filterAndDispatch(files, truncated, { source: 'drop', clientX, clientY })
      })
    },
    [disabled, allowDrop, maxFiles, resetDrag, filterAndDispatch],
  )

  const onPaste = useCallback(
    (e: ClipboardEvent) => {
      if (disabled || !allowPaste) return
      const files = extractClipboardFiles(e.clipboardData)
      if (files.length === 0) return
      e.preventDefault()
      e.stopPropagation()
      filterAndDispatch(files, false, { source: 'paste' })
    },
    [disabled, allowPaste, filterAndDispatch],
  )

  return {
    dragActive,
    resetDrag,
    dropHandlers: {
      onDragEnter,
      onDragOver,
      onDragLeave,
      onDrop,
    },
    pasteHandler: onPaste,
  }
}
