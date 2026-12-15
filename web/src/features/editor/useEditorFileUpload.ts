import { uploadAsset, type AttachmentDestination } from '@/lib/api/assets'
import { mapApiError } from '@/lib/api/errors'
import { formatBytes } from '@/lib/config'
import {
  extractClipboardFiles,
  extractDroppedFiles,
  hasExternalFiles,
} from '@/lib/upload/fileDropPaste'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { EditorView } from '@codemirror/view'
import pLimit from 'p-limit'
import {
  type ClipboardEvent,
  type DragEvent,
  type RefObject,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { attachmentMarkdown } from './attachmentMarkdown'
import {
  addUploadPlaceholder,
  getUploadPlaceholderPos,
  removeUploadPlaceholder,
  updateUploadPlaceholder,
} from './uploadPlaceholderExtension'

type Options = {
  editorViewRef: RefObject<EditorView | null>
  destination: AttachmentDestination
  maxAssetUploadSizeBytes: number
  disabled?: boolean
  canUpload?: boolean
  onDocChange: (view: EditorView) => void
}

export function useEditorFileUpload({
  editorViewRef,
  destination,
  maxAssetUploadSizeBytes,
  disabled = false,
  canUpload = true,
  onDocChange,
}: Options) {
  const { t } = useTranslation('editor')
  const portal = useSiteConfigStore((s) => s.config.portal)
  const pasteUploadEnabled = portal.editorPasteUploadEnabled ?? true
  const dropUploadEnabled = portal.editorDropUploadEnabled ?? true
  const maxConcurrent = Math.max(1, Math.min(portal.editorMaxConcurrentUploads ?? 3, 6))
  const maxFilesPerBatch = Math.max(1, Math.min(portal.editorMaxFilesPerBatch ?? 10, 50))

  const [dragActive, setDragActive] = useState(false)
  const dragDepthRef = useRef(0)
  const controllersRef = useRef<Map<string, AbortController>>(new Map())

  const resetDrag = useCallback(() => {
    dragDepthRef.current = 0
    setDragActive(false)
  }, [])

  useEffect(() => {
    const clear = () => resetDrag()
    window.addEventListener('blur', clear)
    window.addEventListener('dragend', clear)
    return () => {
      window.removeEventListener('blur', clear)
      window.removeEventListener('dragend', clear)
    }
  }, [resetDrag])

  useEffect(() => {
    const ctrls = controllersRef.current
    return () => {
      for (const ctrl of ctrls.values()) {
        ctrl.abort()
      }
      ctrls.clear()
    }
  }, [])

  const uploadSingleFile = useCallback(
    async (file: File, initialAnchorPos?: number) => {
      const view = editorViewRef.current
      if (!view || disabled) return
      if (!canUpload) {
        toast.error(t('markdownEditor.uploadNoPermission'))
        return
      }
      if (file.size > maxAssetUploadSizeBytes) {
        toast.error(
          t('markdownEditor.fileTooLarge', {
            maxSize: formatBytes(maxAssetUploadSizeBytes),
          }),
        )
        return
      }

      const id = `ed_up_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
      const controller = new AbortController()
      controllersRef.current.set(id, controller)

      const startPos =
        initialAnchorPos !== undefined
          ? Math.max(0, Math.min(initialAnchorPos, view.state.doc.length))
          : view.state.selection.main.from

      const cancelUpload = () => {
        controller.abort()
        controllersRef.current.delete(id)
        const currentView = editorViewRef.current
        if (currentView && currentView === view) {
          currentView.dispatch({
            effects: removeUploadPlaceholder.of({ id }),
          })
        }
      }

      view.dispatch({
        effects: addUploadPlaceholder.of({
          id,
          pos: startPos,
          filename: file.name,
          progress: 0,
          cancelLabel: t('markdownEditor.cancelUploadAria'),
          onCancel: cancelUpload,
        }),
      })

      try {
        const res = await uploadAsset(destination, file, {
          signal: controller.signal,
          onProgress: (pct) => {
            const currentView = editorViewRef.current
            if (!currentView || currentView !== view || controller.signal.aborted) return
            currentView.dispatch({
              effects: updateUploadPlaceholder.of({ id, progress: pct }),
            })
          },
        })
        if (controller.signal.aborted) return
        toast.success(t('markdownEditor.uploadedToast', { filename: res.name }))
        if (editorViewRef.current !== view) return

        const markdown = attachmentMarkdown(res.name, file.type, res.file)
        const mappedPos = getUploadPlaceholderPos(view.state, id)
        const from =
          mappedPos !== null
            ? Math.max(0, Math.min(mappedPos, view.state.doc.length))
            : Math.min(startPos, view.state.doc.length)

        view.dispatch({
          changes: { from, insert: markdown },
          selection: { anchor: from + markdown.length },
          effects: removeUploadPlaceholder.of({ id }),
        })
        onDocChange(view)
        editorViewRef.current?.focus()
      } catch (err) {
        const currentView = editorViewRef.current
        if (currentView && currentView === view) {
          currentView.dispatch({
            effects: removeUploadPlaceholder.of({ id }),
          })
        }
        if ((err as { name?: string })?.name === 'AbortError' || controller.signal.aborted) {
          return
        }
        console.error('Upload failed', err)
        toast.error(
          mapApiError(
            err,
            t('markdownEditor.uploadErrorFallback', { filename: file.name }),
          ).message,
        )
      } finally {
        controllersRef.current.delete(id)
      }
    },
    [editorViewRef, disabled, canUpload, maxAssetUploadSizeBytes, destination, onDocChange, t],
  )

  const uploadBatch = useCallback(
    async (files: File[], dropPos?: number) => {
      if (disabled || files.length === 0) return
      if (!canUpload) {
        toast.error(t('markdownEditor.uploadNoPermission'))
        return
      }
      let batch = files
      if (batch.length > maxFilesPerBatch) {
        toast.warning(t('markdownEditor.batchTruncated', { max: maxFilesPerBatch }))
        batch = batch.slice(0, maxFilesPerBatch)
      }
      const limit = pLimit(maxConcurrent)
      const view = editorViewRef.current
      const basePos =
        dropPos !== undefined ? dropPos : view?.state.selection.main.from
      await Promise.all(
        batch.map((file) => limit(() => uploadSingleFile(file, basePos))),
      )
    },
    [disabled, canUpload, maxFilesPerBatch, maxConcurrent, editorViewRef, uploadSingleFile, t],
  )

  const handlePaste = useCallback(
    (event: ClipboardEvent<HTMLDivElement>) => {
      if (disabled || !pasteUploadEnabled) return
      const files = extractClipboardFiles(event.clipboardData)
      if (files.length === 0) return

      event.preventDefault()
      event.stopPropagation()
      void uploadBatch(files)
    },
    [disabled, pasteUploadEnabled, uploadBatch],
  )

  const handleDragEnter = useCallback(
    (event: DragEvent<HTMLDivElement>) => {
      if (disabled || !dropUploadEnabled || !hasExternalFiles(event.dataTransfer)) return
      event.preventDefault()
      event.stopPropagation()
      dragDepthRef.current += 1
      setDragActive(true)
    },
    [disabled, dropUploadEnabled],
  )

  const handleDragOver = useCallback(
    (event: DragEvent<HTMLDivElement>) => {
      if (disabled || !dropUploadEnabled || !hasExternalFiles(event.dataTransfer)) return
      event.preventDefault()
      event.stopPropagation()
      if (event.dataTransfer) {
        event.dataTransfer.dropEffect = canUpload ? 'copy' : 'none'
      }
    },
    [disabled, dropUploadEnabled, canUpload],
  )

  const handleDragLeave = useCallback(
    (event: DragEvent<HTMLDivElement>) => {
      if (disabled || !dropUploadEnabled) return
      event.preventDefault()
      event.stopPropagation()
      dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
      if (dragDepthRef.current === 0) {
        setDragActive(false)
      }
    },
    [disabled, dropUploadEnabled],
  )

  const handleDrop = useCallback(
    (event: DragEvent<HTMLDivElement>) => {
      resetDrag()
      if (disabled || !dropUploadEnabled || !hasExternalFiles(event.dataTransfer)) return

      event.preventDefault()
      event.stopPropagation()

      const view = editorViewRef.current
      const dropPos =
        view?.posAtCoords({ x: event.clientX, y: event.clientY }) ??
        view?.state.selection.main.from

      const dt = event.dataTransfer
      void extractDroppedFiles(dt, maxFilesPerBatch).then(({ files, truncated }) => {
        if (truncated) {
          toast.warning(t('markdownEditor.batchTruncated', { max: maxFilesPerBatch }))
        }
        void uploadBatch(files, dropPos)
      })
    },
    [disabled, dropUploadEnabled, editorViewRef, maxFilesPerBatch, resetDrag, uploadBatch, t],
  )

  return {
    dragActive,
    handlePaste,
    handleDragEnter,
    handleDragOver,
    handleDragLeave,
    handleDrop,
    uploadFileToEditor: uploadSingleFile,
  }
}
