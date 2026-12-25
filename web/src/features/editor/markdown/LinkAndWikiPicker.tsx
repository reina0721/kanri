import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import * as linksAPI from '@/lib/api/links'
import type { LinkSuggestion } from '@kanri/contracts-sdk'
import { useDebounce } from '@/lib/useDebounce'
import { useTreeStore } from '@/stores/tree'
import {
  ExternalLink,
  FileText,
  Globe,
  Link2,
  Loader2,
  Paperclip,
  Search,
  Unlink,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

export interface LinkPickerInitialState {
  mode: 'space' | 'external'
  url?: string
  label?: string
  wikiTarget?: string
  wikiAnchor?: string | null
  wikiAlias?: string | null
  wikiNodePos?: number
  replaceRange?: { from: number; to: number }
}

interface LinkAndWikiPickerProps {
  open: boolean
  spaceId: string
  initial: LinkPickerInitialState | null
  canUpload: boolean
  onClose: () => void
  onSelectWikiLink: (attrs: {
    target: string
    anchor?: string | null
    alias?: string | null
    replaceRange?: { from: number; to: number }
    wikiNodePos?: number
  }) => void
  onSelectNodeLink: (attrs: {
    spaceId: string
    nodeId: string
    label: string
    replaceRange?: { from: number; to: number }
  }) => void
  onSelectExternalLink: (attrs: {
    url: string
    label: string
    replaceRange?: { from: number; to: number }
  }) => void
  onRemoveLink?: () => void
  onUploadAttachment?: () => void
}

function isAllowedLinkUrl(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return false
  return (
    trimmed.startsWith('https://') ||
    trimmed.startsWith('http://') ||
    trimmed.startsWith('mailto:') ||
    trimmed.startsWith('kanri-node://') ||
    trimmed.startsWith('/') ||
    trimmed.startsWith('#')
  )
}

export function LinkAndWikiPicker({
  open,
  spaceId,
  initial,
  canUpload,
  onClose,
  onSelectWikiLink,
  onSelectNodeLink,
  onSelectExternalLink,
  onRemoveLink,
  onUploadAttachment,
}: LinkAndWikiPickerProps) {
  const { t } = useTranslation('editor')
  const [tab, setTab] = useState<'space' | 'external'>('space')
  const [query, setQuery] = useState('')
  const [url, setUrl] = useState('')
  const [label, setLabel] = useState('')
  const [loading, setLoading] = useState(false)
  const [remoteSuggestions, setRemoteSuggestions] = useState<LinkSuggestion[]>([])
  const [selectedIdx, setSelectedIdx] = useState(0)

  const inputRef = useRef<HTMLInputElement | null>(null)
  const panelRef = useRef<HTMLDivElement | null>(null)
  const debouncedQuery = useDebounce(query, 150)
  const treeNodesById = useTreeStore((s) => s.nodesById)

  useEffect(() => {
    if (!open) return
    setTab(initial?.mode ?? 'space')
    setQuery(initial?.wikiTarget ?? '')
    setUrl(initial?.url ?? '')
    setLabel(initial?.label ?? initial?.wikiAlias ?? '')
    setSelectedIdx(0)
    window.requestAnimationFrame(() => inputRef.current?.focus())
  }, [open, initial])

  useEffect(() => {
    if (!open || tab !== 'space' || !spaceId) return
    const ctrl = new AbortController()
    setLoading(true)
    linksAPI
      .suggestInternalLinks({ spaceId, q: debouncedQuery, limit: 14, signal: ctrl.signal })
      .then((items) => {
        if (!ctrl.signal.aborted) {
          setRemoteSuggestions(items)
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) {
          setRemoteSuggestions([])
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [open, tab, spaceId, debouncedQuery])

  // Instant local fallback from loaded tree nodes
  const localSuggestions = useMemo<LinkSuggestion[]>(() => {
    const q = query.trim().toLowerCase()
    const nodes = Object.values(treeNodesById ?? {}).filter(
      (n) => n && n.kind === 'file' && !n.traverseOnly,
    )
    return nodes
      .filter((n) => !q || n.name.toLowerCase().includes(q))
      .slice(0, 12)
      .map((n) => ({
        spaceId,
        nodeId: n.nodeId,
        name: n.name,
        kind: n.kind,
      }))
  }, [treeNodesById, query, spaceId])

  const mergedSuggestions = useMemo(() => {
    const seen = new Set<string>()
    const out: LinkSuggestion[] = []
    for (const item of [...remoteSuggestions, ...localSuggestions]) {
      const key = `${item.spaceId}:${item.nodeId}`
      if (seen.has(key)) continue
      seen.add(key)
      out.push(item)
    }
    return out
  }, [remoteSuggestions, localSuggestions])

  useEffect(() => {
    setSelectedIdx(0)
  }, [mergedSuggestions.length, tab])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      }
    }
    const onMouseDown = (e: MouseEvent) => {
      if (panelRef.current && !panelRef.current.contains(e.target as Node)) {
        onClose()
      }
    }
    document.addEventListener('keydown', onKeyDown, true)
    document.addEventListener('mousedown', onMouseDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown, true)
      document.removeEventListener('mousedown', onMouseDown)
    }
  }, [open, onClose])

  if (!open) return null

  const pickSuggestion = (item: LinkSuggestion) => {
    const cleanTitle = item.name.replace(/\.(md|markdown|mdx)$/i, '')
    if (item.spaceId !== spaceId) {
      onSelectNodeLink({
        spaceId: item.spaceId,
        nodeId: item.nodeId,
        label: label.trim() || cleanTitle,
        replaceRange: initial?.replaceRange,
      })
    } else {
      onSelectWikiLink({
        target: cleanTitle,
        alias: label.trim() && label.trim() !== cleanTitle ? label.trim() : null,
        replaceRange: initial?.replaceRange,
        wikiNodePos: initial?.wikiNodePos,
      })
    }
    onClose()
  }

  const handleExternalSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const clean = url.trim()
    if (!isAllowedLinkUrl(clean)) return
    onSelectExternalLink({
      url: clean,
      label: label.trim(),
      replaceRange: initial?.replaceRange,
    })
    onClose()
  }

  const urlInvalid = url.trim().length > 0 && !isAllowedLinkUrl(url)

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center bg-black/25 px-4 pt-[14vh] backdrop-blur-[1px]">
      <div
        ref={panelRef}
        role="dialog"
        aria-label={t('linkPicker.dialogTitle')}
        className="w-full max-w-md rounded-xl border border-border bg-popover text-popover-foreground shadow-2xl animate-in fade-in-0 zoom-in-95 duration-150"
        data-testid="wysiwyg-link-picker"
      >
        <div className="flex items-center justify-between border-b border-border/70 px-3.5 py-2.5">
          <div className="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setTab('space')}
              className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors ${
                tab === 'space'
                  ? 'bg-background text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
              data-testid="link-picker-tab-space"
            >
              <FileText className="size-3.5" />
              <span>{t('linkPicker.tabSpace')}</span>
            </button>
            <button
              type="button"
              onClick={() => setTab('external')}
              className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors ${
                tab === 'external'
                  ? 'bg-background text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
              data-testid="link-picker-tab-external"
            >
              <Globe className="size-3.5" />
              <span>{t('linkPicker.tabExternal')}</span>
            </button>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label={t('linkPicker.close')}
            className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            <X className="size-4" />
          </button>
        </div>

        {tab === 'space' ? (
          <div className="space-y-2.5 p-3.5">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" />
              <Input
                ref={inputRef}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                  if (e.key === 'ArrowDown') {
                    e.preventDefault()
                    setSelectedIdx((i) =>
                      mergedSuggestions.length > 0 ? (i + 1) % mergedSuggestions.length : 0,
                    )
                  } else if (e.key === 'ArrowUp') {
                    e.preventDefault()
                    setSelectedIdx((i) =>
                      mergedSuggestions.length > 0
                        ? (i - 1 + mergedSuggestions.length) % mergedSuggestions.length
                        : 0,
                    )
                  } else if (e.key === 'Enter') {
                    e.preventDefault()
                    const picked = mergedSuggestions[selectedIdx]
                    if (picked) {
                      pickSuggestion(picked)
                    } else if (query.trim()) {
                      onSelectWikiLink({
                        target: query.trim(),
                        alias: label.trim() || null,
                        replaceRange: initial?.replaceRange,
                        wikiNodePos: initial?.wikiNodePos,
                      })
                      onClose()
                    }
                  }
                }}
                placeholder={t('linkPicker.searchSpacePlaceholder')}
                className="h-8 pl-8 text-xs"
                data-testid="link-picker-space-search"
              />
            </div>

            <div className="max-h-56 space-y-0.5 overflow-y-auto custom-scrollbar">
              {loading && mergedSuggestions.length === 0 ? (
                <div className="flex items-center justify-center py-6 text-muted-foreground">
                  <Loader2 className="size-4 animate-spin" />
                </div>
              ) : mergedSuggestions.length === 0 ? (
                <div className="space-y-2 py-4 text-center text-xs text-muted-foreground">
                  <p>{t('linkPicker.noSpaceResults')}</p>
                  {query.trim() && (
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      className="h-7 gap-1 text-xs"
                      onClick={() => {
                        onSelectWikiLink({
                          target: query.trim(),
                          alias: label.trim() || null,
                          replaceRange: initial?.replaceRange,
                          wikiNodePos: initial?.wikiNodePos,
                        })
                        onClose()
                      }}
                    >
                      <Link2 className="size-3.5" />
                      <span>{t('linkPicker.insertCustomWiki', { title: query.trim() })}</span>
                    </Button>
                  )}
                </div>
              ) : (
                mergedSuggestions.map((item, idx) => (
                  <button
                    key={`${item.spaceId}:${item.nodeId}`}
                    type="button"
                    onMouseEnter={() => setSelectedIdx(idx)}
                    onClick={() => pickSuggestion(item)}
                    className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition-colors ${
                      idx === selectedIdx
                        ? 'bg-primary/12 text-foreground'
                        : 'text-foreground/90 hover:bg-muted/60'
                    }`}
                    data-testid={`link-picker-item-${idx}`}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <FileText className="size-3.5 shrink-0 text-primary" />
                      <span className="min-w-0">
                        <span className="block truncate font-medium">
                          {item.name.replace(/\.(md|markdown|mdx)$/i, '')}
                        </span>
                        {item.path && (
                          <span className="block truncate text-[10px] text-muted-foreground">
                            {item.path}
                          </span>
                        )}
                      </span>
                    </span>
                    {item.spaceId !== spaceId && (
                      <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                        {item.spaceName || t('linkPicker.crossSpaceBadge')}
                      </span>
                    )}
                  </button>
                ))
              )}
            </div>

            {canUpload && onUploadAttachment && (
              <div className="border-t border-border/60 pt-2">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-8 w-full justify-start gap-2 text-xs text-muted-foreground hover:text-foreground"
                  onClick={() => {
                    onClose()
                    onUploadAttachment()
                  }}
                >
                  <Paperclip className="size-3.5" />
                  <span>{t('linkPicker.uploadAndInsert')}</span>
                </Button>
              </div>
            )}
          </div>
        ) : (
          <form onSubmit={handleExternalSubmit} className="space-y-3 p-3.5">
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('linkPicker.urlLabel')}
              </label>
              <Input
                ref={inputRef}
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="https://example.com"
                className="h-8 font-mono text-xs"
                data-testid="link-picker-url-input"
              />
              {urlInvalid && (
                <p className="text-[11px] text-destructive">{t('linkPicker.invalidUrlHint')}</p>
              )}
            </div>

            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('linkPicker.displayTextLabel')}
              </label>
              <Input
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder={t('linkPicker.displayTextPlaceholder')}
                className="h-8 text-xs"
                data-testid="link-picker-label-input"
              />
            </div>

            <div className="flex items-center justify-between gap-2 pt-1">
              <div className="flex items-center gap-1">
                {initial?.url && onRemoveLink && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-8 gap-1 px-2 text-xs text-destructive hover:text-destructive"
                    onClick={() => {
                      onRemoveLink()
                      onClose()
                    }}
                  >
                    <Unlink className="size-3.5" />
                    <span>{t('linkPicker.removeLink')}</span>
                  </Button>
                )}
                {isAllowedLinkUrl(url) && (
                  <a
                    href={url.trim()}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="inline-flex h-8 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
                  >
                    <ExternalLink className="size-3" />
                    <span>{t('linkPicker.openLink')}</span>
                  </a>
                )}
              </div>

              <Button
                type="submit"
                size="sm"
                className="h-8 text-xs"
                disabled={!isAllowedLinkUrl(url)}
                data-testid="link-picker-apply-btn"
              >
                {t('linkPicker.apply')}
              </Button>
            </div>
          </form>
        )}
      </div>
    </div>
  )
}
