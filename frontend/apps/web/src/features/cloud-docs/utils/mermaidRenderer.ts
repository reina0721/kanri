'use client'

import { useEffect, useRef } from 'react'

type MermaidDefault = (typeof import('mermaid'))['default']

let mermaidLoader: Promise<MermaidDefault> | null = null
let activeTheme: 'default' | 'dark' | null = null

function loadMermaid(): Promise<MermaidDefault> {
  if (!mermaidLoader) {
    mermaidLoader = import('mermaid').then((m) => m.default)
  }
  return mermaidLoader
}

const LABEL_SANITIZE_CONFIG = {
  FORBID_TAGS: [
    'form',
    'input',
    'button',
    'textarea',
    'select',
    'option',
    'style',
    'iframe',
    'dialog',
  ],
  FORBID_ATTR: [
    'style',
    'class',
    'popover',
    'popovertarget',
    'popovertargetaction',
    'commandfor',
    'command',
    'name',
  ],
}

async function ensureMermaid(theme: 'default' | 'dark'): Promise<MermaidDefault> {
  const mermaid = await loadMermaid()
  if (activeTheme !== theme) {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: 'antiscript',
      dompurifyConfig: LABEL_SANITIZE_CONFIG,
      theme,
      deterministicIds: true,
      deterministicIDSeed: 'kanri',
    })
    activeTheme = theme
  }
  return mermaid
}

function djb2(str: string): string {
  let h = 5381
  for (let i = 0; i < str.length; i += 1) {
    h = ((h << 5) + h) ^ str.charCodeAt(i)
  }
  return (h >>> 0).toString(36)
}

function normalizeCode(code: string): string {
  const lines = code.replace(/\r\n/g, '\n').split('\n')
  while (lines.length && lines[0]!.trim() === '') lines.shift()
  while (lines.length && lines[lines.length - 1]!.trim() === '') lines.pop()
  const indents = lines
    .filter((l) => l.trim() !== '')
    .map((l) => l.match(/^(\s+)/)?.[1]?.length ?? 0)
  const min = indents.length ? Math.min(...indents) : 0
  return lines.map((l) => l.slice(min)).join('\n')
}

export function useMermaidRenderer(options: {
  containerRef: React.RefObject<HTMLDivElement | null>
  sandboxRef: React.RefObject<HTMLDivElement | null>
  code: string
  theme: 'default' | 'dark'
  onSvgReady?: (svgMarkup: string | null) => void
  onError?: (err: string | null) => void
}): void {
  const { containerRef, sandboxRef, code, theme, onSvgReady, onError } = options
  const lastHashRef = useRef<string | null>(null)

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    let cancelled = false

    const renderDiagram = async () => {
      const normalized = normalizeCode(code)
      if (!normalized) {
        el.replaceChildren()
        lastHashRef.current = null
        onSvgReady?.(null)
        onError?.(null)
        return
      }
      const hash = djb2(`${normalized}|${theme}`)
      if (lastHashRef.current === hash) {
        onError?.(null)
        return
      }
      const sandbox = sandboxRef.current
      if (!sandbox) return
      try {
        const mermaid = await ensureMermaid(theme)
        await mermaid.parse(normalized)
        const uniqueId = `kanri-mermaid-${hash}-${Math.random().toString(36).slice(2, 6)}`
        const { svg } = await mermaid.render(uniqueId, normalized, sandbox)
        if (cancelled) return

        const tpl = document.createElement('template')
        tpl.innerHTML = svg
        const svgEl = tpl.content.querySelector('svg') as SVGSVGElement | null
        if (!svgEl) throw new Error('Mermaid produced no SVG output')
        svgEl.style.maxWidth = '100%'
        svgEl.style.height = 'auto'
        svgEl.setAttribute('preserveAspectRatio', 'xMidYMid meet')

        el.replaceChildren(svgEl)
        lastHashRef.current = hash
        onSvgReady?.(svgEl.outerHTML)
        onError?.(null)
      } catch (err) {
        if (cancelled) return
        lastHashRef.current = null
        onSvgReady?.(null)
        onError?.(err instanceof Error ? err.message : String(err))
      }
    }

    const raf = requestAnimationFrame(() => {
      void renderDiagram()
    })
    return () => {
      cancelled = true
      cancelAnimationFrame(raf)
    }
  }, [containerRef, sandboxRef, code, theme, onSvgReady, onError])
}

export function downloadSvgMarkup(svgMarkup: string, filename = 'diagram.svg'): void {
  const blob = new Blob([svgMarkup], { type: 'image/svg+xml;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
