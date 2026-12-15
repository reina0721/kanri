import { useCallback, useEffect, useRef, useState, type ClipboardEvent, type DragEvent } from 'react'

const GENERIC_CLIPBOARD_NAMES = new Set([
  '',
  'image.png',
  'image.jpg',
  'image.jpeg',
  'image.webp',
  'image.gif',
  'blob',
  'clipboard.png',
  'pasted-image.png',
])

const MIME_TO_EXT: Record<string, string> = {
  'image/png': 'png',
  'image/jpeg': 'jpg',
  'image/webp': 'webp',
  'image/gif': 'gif',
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
  const lower = (file.name || '').trim().toLowerCase()
  if (!GENERIC_CLIPBOARD_NAMES.has(lower)) return file
  const mime = (file.type || '').toLowerCase().split(';')[0]?.trim() || ''
  const ext = MIME_TO_EXT[mime] || (mime.startsWith('image/') ? mime.slice(6).split('+')[0] : 'bin')
  const stamp = [
    now.getFullYear(),
    pad2(now.getMonth() + 1),
    pad2(now.getDate()),
    '-',
    pad2(now.getHours()),
    pad2(now.getMinutes()),
    pad2(now.getSeconds()),
  ].join('')
  const prefix = mime.startsWith('image/') || lower.startsWith('image') ? 'screenshot' : 'pasted-file'
  const suffix = index > 0 ? `-${index + 1}` : ''
  return new File([file], `${prefix}-${stamp}${suffix}.${ext || 'bin'}`, {
    type: file.type,
    lastModified: file.lastModified || now.getTime(),
  })
}

export function hasExternalFiles(dt: DataTransfer | null | undefined): boolean {
  if (!dt) return false
  if (dt.types && Array.from(dt.types).includes('Files')) return true
  return (dt.files?.length ?? 0) > 0
}

export function extractClipboardFiles(dt: DataTransfer | null | undefined): File[] {
  if (!dt) return []
  const out: File[] = []
  if (dt.items && dt.items.length > 0) {
    for (const item of Array.from(dt.items)) {
      if (item.kind === 'file') {
        const f = item.getAsFile()
        if (f) out.push(f)
      }
    }
  }
  if (out.length === 0 && dt.files && dt.files.length > 0) {
    out.push(...Array.from(dt.files))
  }
  const now = new Date()
  return out.map((f, idx) => formatSemanticClipboardFilename(f, idx, now))
}

export function useFileDropPaste({
  disabled = false,
  allowDrop = true,
  allowPaste = true,
  accept,
  maxFiles,
  onFiles,
}: {
  disabled?: boolean
  allowDrop?: boolean
  allowPaste?: boolean
  accept?: string[]
  maxFiles?: number
  onFiles: (files: File[]) => void
}) {
  const [dragActive, setDragActive] = useState(false)
  const depthRef = useRef(0)

  const reset = useCallback(() => {
    depthRef.current = 0
    setDragActive(false)
  }, [])

  useEffect(() => {
    window.addEventListener('blur', reset)
    window.addEventListener('dragend', reset)
    return () => {
      window.removeEventListener('blur', reset)
      window.removeEventListener('dragend', reset)
    }
  }, [reset])

  const filterFiles = useCallback(
    (incoming: File[]) => {
      let list = incoming
      if (accept && accept.length > 0) {
        list = list.filter((f) => {
          const lowerName = f.name.toLowerCase()
          const mime = (f.type || '').toLowerCase().split(';')[0]?.trim()
          return accept.some((pat) => {
            const p = pat.trim().toLowerCase()
            if (p === '*' || p === '*/*') return true
            if (p.startsWith('.')) return lowerName.endsWith(p)
            if (p.endsWith('/*')) return Boolean(mime && mime.startsWith(p.slice(0, -1)))
            return Boolean(mime && mime === p)
          })
        })
      }
      if (maxFiles && maxFiles > 0) {
        list = list.slice(0, maxFiles)
      }
      if (list.length > 0) onFiles(list)
    },
    [accept, maxFiles, onFiles],
  )

  const onDragEnter = useCallback(
    (e: DragEvent) => {
      if (disabled || !allowDrop || !hasExternalFiles(e.dataTransfer)) return
      e.preventDefault()
      e.stopPropagation()
      depthRef.current += 1
      setDragActive(true)
    },
    [disabled, allowDrop],
  )

  const onDragOver = useCallback(
    (e: DragEvent) => {
      if (disabled || !allowDrop || !hasExternalFiles(e.dataTransfer)) return
      e.preventDefault()
      e.stopPropagation()
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
    },
    [disabled, allowDrop],
  )

  const onDragLeave = useCallback(
    (e: DragEvent) => {
      if (disabled || !allowDrop) return
      e.preventDefault()
      e.stopPropagation()
      depthRef.current = Math.max(0, depthRef.current - 1)
      if (depthRef.current === 0) setDragActive(false)
    },
    [disabled, allowDrop],
  )

  const onDrop = useCallback(
    (e: DragEvent) => {
      reset()
      if (disabled || !allowDrop || !hasExternalFiles(e.dataTransfer)) return
      e.preventDefault()
      e.stopPropagation()
      const files = Array.from(e.dataTransfer?.files ?? [])
      filterFiles(files)
    },
    [disabled, allowDrop, reset, filterFiles],
  )

  const onPaste = useCallback(
    (e: ClipboardEvent) => {
      if (disabled || !allowPaste) return
      const files = extractClipboardFiles(e.clipboardData)
      if (files.length === 0) return
      e.preventDefault()
      e.stopPropagation()
      filterFiles(files)
    },
    [disabled, allowPaste, filterFiles],
  )

  return {
    dragActive,
    dropHandlers: { onDragEnter, onDragOver, onDragLeave, onDrop },
    pasteHandler: onPaste,
  }
}
