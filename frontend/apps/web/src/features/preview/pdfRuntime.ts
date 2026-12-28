'use client'

import type * as PdfjsModule from 'pdfjs-dist'

export type PdfjsLib = typeof PdfjsModule
export type PDFDocumentProxy = PdfjsModule.PDFDocumentProxy
export type PDFDocumentLoadingTask = PdfjsModule.PDFDocumentLoadingTask
export type RenderTask = PdfjsModule.RenderTask

let pdfjsPromise: Promise<PdfjsLib> | null = null

/**
 * SSR-safe lazy loader for pdfjs-dist.
 * Guarantees pdfjs-dist (which touches DOMMatrix/window globals) is NEVER evaluated during SSR.
 */
export async function loadPdfjs(): Promise<PdfjsLib> {
  if (typeof window === 'undefined') {
    throw new Error('pdfjs-dist can only be loaded in the browser')
  }
  if (!pdfjsPromise) {
    pdfjsPromise = import('pdfjs-dist').then((mod) => {
      if (!mod.GlobalWorkerOptions.workerSrc) {
        mod.GlobalWorkerOptions.workerSrc = new URL(
          'pdfjs-dist/build/pdf.worker.min.mjs',
          import.meta.url,
        ).toString()
      }
      return mod
    })
  }
  return pdfjsPromise
}
