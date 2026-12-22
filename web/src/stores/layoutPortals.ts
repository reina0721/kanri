// stores/layoutPortals.ts
// The elements AppLayout renders for pages to portal into (subheader, TOC
// pane). Pages take them from here instead of document.getElementById:
// rendered page content may carry the same ids, and the TOC pane sits after
// the article in the DOM, so an id lookup could return an element of the page.

import { create } from 'zustand'

export type EditorLayoutKind = 'none' | 'stage' | 'viewport'

type LayoutPortalsStore = {
  subheaderRoot: HTMLElement | null
  tocPaneRoot: HTMLElement | null
  editorLayoutKind: EditorLayoutKind
  setSubheaderRoot: (element: HTMLElement | null) => void
  setTocPaneRoot: (element: HTMLElement | null) => void
  setEditorLayoutKind: (kind: EditorLayoutKind) => void
}

export const useLayoutPortalsStore = create<LayoutPortalsStore>()((set) => ({
  subheaderRoot: null,
  tocPaneRoot: null,
  editorLayoutKind: 'none',
  setSubheaderRoot: (subheaderRoot) => set({ subheaderRoot }),
  setTocPaneRoot: (tocPaneRoot) => set({ tocPaneRoot }),
  setEditorLayoutKind: (editorLayoutKind) => set({ editorLayoutKind }),
}))
