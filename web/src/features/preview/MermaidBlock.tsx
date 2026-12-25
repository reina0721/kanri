import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import i18next from '@/lib/i18n'
import copy from 'copy-to-clipboard'
import { Check, Code2, Copy, Download, Maximize2, RefreshCw, ZoomIn, ZoomOut, RotateCcw } from 'lucide-react'
import { memo, RefObject, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TransformComponent, TransformWrapper } from 'react-zoom-pan-pinch'
import type { MermaidRenderError } from './useMermaidInjector'
import { useMermaidInjector } from './useMermaidInjector'

export default memo(function MermaidBlock({
  code,
  dataLine,
  theme,
  sandboxRef,
}: {
  code: string
  dataLine?: string
  theme: 'default' | 'dark'
  sandboxRef: RefObject<HTMLDivElement | null>
}) {
  const { t } = useTranslation('viewer')
  const { disableDownload } = useWatermarkProtection()
  const containerRef = useRef<HTMLDivElement | null>(null)
  const expandedSvgHostRef = useRef<HTMLDivElement | null>(null)
  const [error, setError] = useState<MermaidRenderError | null>(null)
  const [showSource, setShowSource] = useState(false)
  const [expandedOpen, setExpandedOpen] = useState(false)
  const [copied, setCopied] = useState(false)

  useMermaidInjector({
    containerRef,
    sandboxRef,
    code,
    dataLine,
    theme,
    onError: setError,
  })

  useEffect(() => {
    if (!expandedOpen) return
    const timer = window.setTimeout(() => {
      const host = expandedSvgHostRef.current
      const svg = containerRef.current?.querySelector('svg')
      if (!host || !svg) return
      host.replaceChildren(svg.cloneNode(true))
    }, 0)
    return () => window.clearTimeout(timer)
  }, [expandedOpen, code, theme])

  const handleCopyCode = async () => {
    const ok = await copy(code)
    if (ok) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    }
  }

  const handleExpand = () => {
    const svg = containerRef.current?.querySelector('svg')
    if (!svg) return
    setExpandedOpen(true)
  }

  const handleDownloadSvg = () => {
    if (disableDownload) return
    const svg = containerRef.current?.querySelector('svg')
    if (!svg) return
    const blob = new Blob([svg.outerHTML], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'diagram.svg'
    document.body.appendChild(a)
    a.click()
    a.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  if (error?.isChunkLoadError) {
    return (
      <div
        ref={containerRef}
        className="border-destructive/40 bg-destructive/5 my-4 max-w-full rounded-md border p-4 whitespace-normal"
      >
        <p className="text-destructive text-sm font-medium">
          {t('mermaid.chunkLoadError')}
        </p>
        <Button
          onClick={() => window.location.reload()}
          size="sm"
          className="mt-3 gap-2"
        >
          <RefreshCw className="h-4 w-4" />
          {i18next.t('errorBoundary.reloadButton', { ns: 'common' })}
        </Button>
      </div>
    )
  }

  if (error) {
    return (
      <div
        ref={containerRef}
        className="border-destructive/40 bg-destructive/5 my-4 max-w-full rounded-md border p-4 whitespace-normal"
      >
        <p className="text-destructive text-sm font-medium">
          {t('mermaid.renderError')}
        </p>
        <p className="text-muted-foreground mt-2 pr-12 text-sm break-words">
          {error.message}
        </p>
        <pre className="bg-muted-surface mt-3 overflow-x-auto rounded-md p-3 text-sm">
          <code>{code}</code>
        </pre>
      </div>
    )
  }

  return (
    <div className="mermaid-card group my-5 overflow-hidden rounded-xl border border-border/70 bg-surface/60">
      <div className="flex items-center justify-between border-b border-border/50 bg-surface-alt/60 px-3 py-1.5 text-xs text-muted-foreground">
        <span className="font-mono text-[11px] font-medium uppercase tracking-wider">Mermaid</span>
        <div className="flex items-center gap-1">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-6 gap-1 px-2 text-[11px]"
            onClick={() => setShowSource((v) => !v)}
          >
            <Code2 className="size-3.5" />
            <span>{showSource ? t('mermaid.diagramView', { defaultValue: 'Diagram' }) : t('mermaid.sourceView', { defaultValue: 'Source' })}</span>
          </Button>
          {!disableDownload && (
            <>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                onClick={handleCopyCode}
                title={t('codeBlock.copyTooltip')}
                aria-label={t('codeBlock.copyAriaLabel')}
              >
                {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                onClick={handleDownloadSvg}
                title={t('mermaid.downloadSvg', { defaultValue: 'Download SVG' })}
                aria-label={t('mermaid.downloadSvg', { defaultValue: 'Download SVG' })}
              >
                <Download className="size-3.5" />
              </Button>
            </>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-6 w-6"
            onClick={handleExpand}
            title={t('mermaid.expand', { defaultValue: 'Zoom diagram' })}
            aria-label={t('mermaid.expand', { defaultValue: 'Zoom diagram' })}
          >
            <Maximize2 className="size-3.5" />
          </Button>
        </div>
      </div>
      <div
        ref={containerRef}
        className={`flex justify-center overflow-x-auto p-4 ${showSource ? 'hidden' : ''}`}
      />
      {showSource && (
        <pre className="m-0 overflow-x-auto bg-surface p-4 text-xs leading-relaxed">
          <code>{code}</code>
        </pre>
      )}
      <Dialog open={expandedOpen} onOpenChange={setExpandedOpen}>
        <DialogContent className="flex h-[85vh] max-w-[92vw] flex-col p-0">
          <DialogHeader className="border-b px-4 py-3">
            <DialogTitle className="text-sm font-semibold">Mermaid</DialogTitle>
          </DialogHeader>
          <div className="relative min-h-0 flex-1 overflow-hidden bg-background">
            <TransformWrapper initialScale={1} minScale={0.3} maxScale={5} centerOnInit>
              {({ zoomIn, zoomOut, resetTransform }) => (
                <>
                  <div className="absolute right-3 top-3 z-10 flex items-center gap-1 rounded-lg border bg-background/90 p-1 shadow-sm backdrop-blur-sm">
                    <Button type="button" size="icon" variant="ghost" className="h-7 w-7" onClick={() => zoomIn()}>
                      <ZoomIn className="size-4" />
                    </Button>
                    <Button type="button" size="icon" variant="ghost" className="h-7 w-7" onClick={() => zoomOut()}>
                      <ZoomOut className="size-4" />
                    </Button>
                    <Button type="button" size="icon" variant="ghost" className="h-7 w-7" onClick={() => resetTransform()}>
                      <RotateCcw className="size-4" />
                    </Button>
                  </div>
                  <TransformComponent wrapperStyle={{ width: '100%', height: '100%' }}>
                    <div
                      ref={expandedSvgHostRef}
                      className="flex min-h-[70vh] min-w-[80vw] items-center justify-center p-8"
                    />
                  </TransformComponent>
                </>
              )}
            </TransformWrapper>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
})
