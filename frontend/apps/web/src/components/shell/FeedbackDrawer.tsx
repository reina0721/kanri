'use client'

import { useEffect, useRef, useState, type FormEvent } from 'react'
import { usePathname } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeft,
  Loader2,
  MessageSquarePlus,
  Paperclip,
  Send,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { feedbackAPI, mapApiError } from '@/lib/api'
import type { FeedbackAttachmentInput } from '@/lib/api/feedback'
import { formatDateTime } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'

export function FeedbackDrawer() {
  const { t, i18n } = useTranslation('kanri')
  const pathname = usePathname() || '/'
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const open = useWorkspaceUiStore((s) => s.feedbackOpen)
  const initialTab = useWorkspaceUiStore((s) => s.feedbackInitialTab)
  const setOpen = useWorkspaceUiStore((s) => s.setFeedbackOpen)
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)

  const fbPolicy = siteConfig.feedback
  const categories =
    fbPolicy.categories && fbPolicy.categories.length > 0
      ? fbPolicy.categories
      : ['bug', 'feature', 'ux', 'performance', 'security', 'other']

  const [tab, setTab] = useState<'submit' | 'mine'>(initialTab)
  const [category, setCategory] = useState(categories[0] ?? 'bug')
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [attachments, setAttachments] = useState<FeedbackAttachmentInput[]>([])
  const [uploading, setUploading] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [replyBody, setReplyBody] = useState('')
  const [replying, setReplying] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (open) setTab(initialTab)
  }, [open, initialTab])

  const listQuery = useQuery({
    queryKey: ['feedback', 'mine'],
    queryFn: ({ signal }) => feedbackAPI.listMyFeedback({ pageSize: 30, signal }),
    enabled: open && tab === 'mine',
  })

  const detailQuery = useQuery({
    queryKey: ['feedback', 'detail', selectedId],
    queryFn: ({ signal }) => feedbackAPI.getMyFeedback(selectedId!, signal),
    enabled: open && Boolean(selectedId),
  })

  const handleFilePick = async (files: FileList | null) => {
    if (!files || files.length === 0) return
    setUploading(true)
    try {
      const uploaded: FeedbackAttachmentInput[] = []
      for (const file of Array.from(files)) {
        const blob = await feedbackAPI.uploadBlobQuick(file)
        uploaded.push({
          blobHash: blob.sha256,
          filename: file.name,
        })
      }
      setAttachments((prev) => [...prev, ...uploaded].slice(0, fbPolicy.maxAttachmentsPerSubmission))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setUploading(false)
    }
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!title.trim() || !description.trim()) return
    setSubmitting(true)
    try {
      const created = await feedbackAPI.createFeedback({
        category,
        title: title.trim(),
        description: description.trim(),
        attachments: attachments.length > 0 ? attachments : undefined,
        clientContext: fbPolicy.allowContextCapture
          ? {
              app: 'web',
              pageUrl: pathname,
              spaceId: activeSpaceId || undefined,
              locale: i18n.language,
              viewport:
                typeof window !== 'undefined'
                  ? `${window.innerWidth}x${window.innerHeight}`
                  : undefined,
            }
          : undefined,
      })
      toast.success(`${created.ticketNo || created.feedbackId}`)
      setTitle('')
      setDescription('')
      setAttachments([])
      await queryClient.invalidateQueries({ queryKey: ['feedback'] })
      setSelectedId(created.feedbackId)
      setTab('mine')
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleReply = async (e: FormEvent) => {
    e.preventDefault()
    if (!selectedId || !replyBody.trim()) return
    setReplying(true)
    try {
      await feedbackAPI.addMyFeedbackReply(selectedId, { body: replyBody.trim() })
      setReplyBody('')
      await queryClient.invalidateQueries({ queryKey: ['feedback', 'detail', selectedId] })
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setReplying(false)
    }
  }

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetContent side="right" className="p-0 sm:max-w-lg" data-testid="feedback-drawer">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <MessageSquarePlus className="size-4 text-primary" />
            <span>{t('shell.rail.feedback')}</span>
          </SheetTitle>
        </SheetHeader>

        <Tabs
          value={tab}
          onValueChange={(v) => {
            setTab(v as 'submit' | 'mine')
            if (v === 'submit') setSelectedId(null)
          }}
          className="flex flex-1 flex-col overflow-hidden"
        >
          <div className="border-b px-5 py-2.5">
            <TabsList className="grid w-full grid-cols-2">
              <TabsTrigger value="submit">{t('feedback.tabSubmit')}</TabsTrigger>
              <TabsTrigger value="mine">{t('feedback.tabMine')}</TabsTrigger>
            </TabsList>
          </div>

          <TabsContent value="submit" className="mt-0 flex-1 overflow-y-auto p-5">
            <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
              <div className="space-y-1.5">
                <Label htmlFor="fb-cat">{t('feedback.categoryLabel')}</Label>
                <select
                  id="fb-cat"
                  value={category}
                  onChange={(e) => setCategory(e.target.value)}
                  className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                >
                  {categories.map((cat) => (
                    <option key={cat} value={cat}>
                      {t(`feedback.category.${cat}`, cat)}
                    </option>
                  ))}
                </select>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="fb-title">{t('feedback.titleLabel')}</Label>
                <Input
                  id="fb-title"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  maxLength={fbPolicy.maxTitleLength}
                  required
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="fb-desc">{t('feedback.descriptionLabel')}</Label>
                <Textarea
                  id="fb-desc"
                  rows={5}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  maxLength={fbPolicy.maxDescriptionLength}
                  required
                />
              </div>

              {fbPolicy.allowAttachments && (
                <div className="space-y-2">
                  <input
                    ref={fileInputRef}
                    type="file"
                    multiple
                    className="hidden"
                    onChange={(e) => {
                      void handleFilePick(e.target.files)
                      e.target.value = ''
                    }}
                  />
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={uploading}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    {uploading ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Paperclip className="size-3.5" />
                    )}
                    <span>{t('tree.uploadFiles')}</span>
                  </Button>
                  {attachments.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {attachments.map((att) => (
                        <Badge key={att.blobHash} variant="secondary" className="gap-1">
                          <span className="max-w-[140px] truncate">{att.filename}</span>
                          <button
                            type="button"
                            aria-label={t('common.remove')}
                            onClick={() =>
                              setAttachments((prev) =>
                                prev.filter((a) => a.blobHash !== att.blobHash),
                              )
                            }
                            className="cursor-pointer"
                          >
                            <X className="size-3" />
                          </button>
                        </Badge>
                      ))}
                    </div>
                  )}
                </div>
              )}

              <Button type="submit" className="w-full" disabled={submitting || uploading}>
                {submitting ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Send className="size-4" />
                )}
                <span>{t('feedback.submitBtn')}</span>
              </Button>
            </form>
          </TabsContent>

          <TabsContent value="mine" className="mt-0 flex flex-1 flex-col overflow-hidden">
            {selectedId ? (
              <div className="flex flex-1 flex-col overflow-hidden">
                <div className="flex items-center gap-2 border-b px-4 py-2">
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => setSelectedId(null)}
                  >
                    <ArrowLeft className="size-3.5" />
                    {t('common.back')}
                  </Button>
                  <span className="truncate font-mono text-xs text-muted-foreground">
                    {detailQuery.data?.item.ticketNo}
                  </span>
                </div>
                <ScrollArea className="flex-1 p-4">
                  {detailQuery.isLoading ? (
                    <div className="flex justify-center py-8">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  ) : detailQuery.data ? (
                    <div className="space-y-4">
                      <div>
                        <div className="flex items-center gap-2">
                          <Badge variant="secondary">{detailQuery.data.item.status}</Badge>
                          <span className="text-xs text-muted-foreground">
                            {formatDateTime(detailQuery.data.item.createdAt, i18n.language)}
                          </span>
                        </div>
                        <h3 className="mt-2 font-semibold">{detailQuery.data.item.title}</h3>
                        <p className="mt-1 whitespace-pre-wrap text-sm text-muted-foreground">
                          {detailQuery.data.item.description}
                        </p>
                      </div>

                      <div className="space-y-2 border-t pt-3">
                        {(detailQuery.data.replies ?? []).map((reply) => (
                          <div key={reply.replyId} className="rounded-lg border bg-muted/30 p-3 text-sm">
                            <div className="flex items-center justify-between text-xs text-muted-foreground">
                              <span>{reply.author?.nickname || reply.author?.username || 'User'}</span>
                              <span>{formatDateTime(reply.createdAt, i18n.language)}</span>
                            </div>
                            <p className="mt-1 whitespace-pre-wrap">{reply.body}</p>
                          </div>
                        ))}
                      </div>
                    </div>
                  ) : null}
                </ScrollArea>
                {fbPolicy.allowUserReplies &&
                  detailQuery.data &&
                  detailQuery.data.item.status !== 'closed' && (
                    <form
                      onSubmit={(e) => void handleReply(e)}
                      className="flex gap-2 border-t p-3"
                    >
                      <Input
                        value={replyBody}
                        onChange={(e) => setReplyBody(e.target.value)}
                        placeholder={t('feedback.replyPlaceholder')}
                      />
                      <Button
                        type="submit"
                        size="icon"
                        aria-label={t('feedback.sendReplyBtn')}
                        disabled={replying || !replyBody.trim()}
                      >
                        {replying ? (
                          <Loader2 className="size-4 animate-spin" />
                        ) : (
                          <Send className="size-4" />
                        )}
                      </Button>
                    </form>
                  )}
              </div>
            ) : (
              <ScrollArea className="flex-1">
                {listQuery.isLoading ? (
                  <div className="flex justify-center py-12">
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                  </div>
                ) : (listQuery.data?.items ?? []).length === 0 ? (
                  <div className="py-16 text-center text-sm text-muted-foreground">
                    {t('feedback.emptyMine')}
                  </div>
                ) : (
                  <div className="divide-y">
                    {(listQuery.data?.items ?? []).map((item) => (
                      <button
                        key={item.feedbackId}
                        type="button"
                        onClick={() => setSelectedId(item.feedbackId)}
                        className="flex w-full flex-col gap-1 px-5 py-3.5 text-left transition-colors hover:bg-muted/50 cursor-pointer"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-mono text-xs text-muted-foreground">
                            {item.ticketNo}
                          </span>
                          <Badge variant="secondary">{item.status}</Badge>
                        </div>
                        <p className="truncate text-sm font-medium">{item.title}</p>
                        <span className="text-[11px] text-muted-foreground">
                          {formatDateTime(item.createdAt, i18n.language)}
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </ScrollArea>
            )}
          </TabsContent>
        </Tabs>
      </SheetContent>
    </Sheet>
  )
}
