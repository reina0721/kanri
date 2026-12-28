'use client'

import { FileText, Globe, Loader2, Paperclip, Search, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { suggestInternalLinks, type LinkSuggestionItem } from '../api'

export interface LinkAndWikiPickerModalProps {
  open: boolean
  spaceId: string
  initialUrl?: string
  initialText?: string
  canUpload?: boolean
  onOpenChange: (open: boolean) => void
  onSelectWikiLink: (target: string, alias?: string) => void
  onSelectExternalLink: (url: string, label?: string) => void
  onRemoveLink?: () => void
  onUploadAttachment?: () => void
}

function isSafeLinkUrl(raw: string): boolean {
  const s = raw.trim()
  if (!s) return false
  return (
    s.startsWith('https://') ||
    s.startsWith('http://') ||
    s.startsWith('mailto:') ||
    s.startsWith('kanri-node://') ||
    s.startsWith('/') ||
    s.startsWith('#')
  )
}

export function LinkAndWikiPickerModal({
  open,
  spaceId,
  initialUrl = '',
  initialText = '',
  canUpload = true,
  onOpenChange,
  onSelectWikiLink,
  onSelectExternalLink,
  onRemoveLink,
  onUploadAttachment,
}: LinkAndWikiPickerModalProps) {
  const { t } = useTranslation('kanri')
  const [tab, setTab] = useState<'pages' | 'external'>(initialUrl ? 'external' : 'pages')
  const [query, setQuery] = useState('')
  const [suggestions, setSuggestions] = useState<LinkSuggestionItem[]>([])
  const [loading, setLoading] = useState(false)
  const [url, setUrl] = useState(initialUrl)
  const [label, setLabel] = useState(initialText)

  useEffect(() => {
    if (!open) return
    setUrl(initialUrl)
    setLabel(initialText)
    setTab(initialUrl ? 'external' : 'pages')
    setQuery('')
  }, [open, initialUrl, initialText])

  useEffect(() => {
    if (!open || tab !== 'pages') return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      setLoading(true)
      suggestInternalLinks({ q: query || undefined, spaceId, limit: 15, signal: controller.signal })
        .then((res) => setSuggestions(res))
        .catch(() => {
          if (!controller.signal.aborted) setSuggestions([])
        })
        .finally(() => {
          if (!controller.signal.aborted) setLoading(false)
        })
    }, 150)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [open, tab, query, spaceId])

  const urlValid = isSafeLinkUrl(url)

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md" data-testid="cloud-doc-link-picker">
        <DialogHeader>
          <DialogTitle>{t('cloudDocs.linkPicker.title')}</DialogTitle>
        </DialogHeader>

        <Tabs value={tab} onValueChange={(v) => setTab(v as 'pages' | 'external')}>
          <TabsList className="grid w-full grid-cols-2">
            <TabsTrigger value="pages" className="gap-1.5 text-xs">
              <FileText className="size-3.5" />
              {t('cloudDocs.linkPicker.tabPages')}
            </TabsTrigger>
            <TabsTrigger value="external" className="gap-1.5 text-xs">
              <Globe className="size-3.5" />
              {t('cloudDocs.linkPicker.tabExternal')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value="pages" className="mt-3 space-y-3">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-2.5 size-4 text-muted-foreground" />
              <Input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('cloudDocs.linkPicker.searchPlaceholder')}
                className="pl-8 text-sm"
                autoFocus
              />
            </div>

            <div className="max-h-56 space-y-1 overflow-y-auto rounded-lg border p-1">
              {loading ? (
                <div className="flex items-center justify-center py-6 text-muted-foreground">
                  <Loader2 className="size-4 animate-spin" />
                </div>
              ) : suggestions.length === 0 ? (
                <p className="py-5 text-center text-xs text-muted-foreground">
                  {t('cloudDocs.linkPicker.noResults')}
                </p>
              ) : (
                suggestions.map((item) => {
                  const title = item.title || item.name || item.nodeId
                  return (
                    <button
                      key={`${item.spaceId}:${item.nodeId}`}
                      type="button"
                      onClick={() => {
                        onSelectWikiLink(title, label.trim() || undefined)
                        onOpenChange(false)
                      }}
                      className="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs transition-colors hover:bg-muted"
                    >
                      <FileText className="size-3.5 shrink-0 text-primary" />
                      <span className="min-w-0 flex-1 truncate font-medium">{title}</span>
                      {item.spaceName && item.spaceId !== spaceId && (
                        <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                          {item.spaceName}
                        </span>
                      )}
                    </button>
                  )
                })
              )}
            </div>

            {query.trim() && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-full text-xs"
                onClick={() => {
                  onSelectWikiLink(query.trim(), label.trim() || undefined)
                  onOpenChange(false)
                }}
              >
                {t('cloudDocs.linkPicker.insertWiki', { title: query.trim() })}
              </Button>
            )}

            {canUpload && onUploadAttachment && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="w-full gap-1.5 text-xs text-muted-foreground"
                onClick={() => {
                  onOpenChange(false)
                  onUploadAttachment()
                }}
              >
                <Paperclip className="size-3.5" />
                {t('cloudDocs.linkPicker.uploadFile')}
              </Button>
            )}
          </TabsContent>

          <TabsContent value="external" className="mt-3">
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                if (!urlValid) return
                onSelectExternalLink(url.trim(), label.trim() || undefined)
                onOpenChange(false)
              }}
            >
              <div className="space-y-1.5">
                <Label className="text-xs">{t('cloudDocs.linkPicker.urlLabel')}</Label>
                <Input
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  placeholder={t('cloudDocs.linkPicker.urlPlaceholder')}
                  className="text-sm"
                  autoFocus
                />
                {url.trim() && !urlValid && (
                  <p className="text-[11px] text-destructive">
                    {t('cloudDocs.linkPicker.urlInvalid')}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label className="text-xs">{t('cloudDocs.linkPicker.textLabel')}</Label>
                <Input
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder={t('cloudDocs.linkPicker.textPlaceholder')}
                  className="text-sm"
                />
              </div>

              <div className="flex items-center justify-between pt-2">
                {initialUrl && onRemoveLink ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="gap-1 text-xs text-destructive hover:text-destructive"
                    onClick={() => {
                      onRemoveLink()
                      onOpenChange(false)
                    }}
                  >
                    <Trash2 className="size-3.5" />
                    {t('cloudDocs.linkPicker.remove')}
                  </Button>
                ) : (
                  <span />
                )}
                <Button type="submit" size="sm" disabled={!urlValid}>
                  {t('cloudDocs.linkPicker.apply')}
                </Button>
              </div>
            </form>
          </TabsContent>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
