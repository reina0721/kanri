'use client'

import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useEditor, EditorContent } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import Placeholder from '@tiptap/extension-placeholder'
import TaskList from '@tiptap/extension-task-list'
import TaskItem from '@tiptap/extension-task-item'
import Highlight from '@tiptap/extension-highlight'
import TipTapLink from '@tiptap/extension-link'
import {
  Bold,
  Check,
  Code,
  Eye,
  EyeOff,
  FileText,
  Heading2,
  Heading3,
  Italic,
  List,
  ListChecks,
  ListOrdered,
  Loader2,
  MessageSquare,
  Quote,
  Send,
  Strikethrough,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, resolveApiUrl } from '@/lib/api'
import { cn, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Separator } from '@/components/ui/separator'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import {
  addBitableRecordComment,
  getBitableRecordDoc,
  listBitableRecordComments,
  saveBitableRecordDoc,
  type BitableField,
  type BitableRecord,
  type BitableRecordComment,
  type BitableRecordDoc,
  type BitableSelectOption,
  type DirectoryUserCard,
} from './api'
import { getRecordFieldValue, getRecordTitle, getUserDisplayName } from './helpers'
import { BitableCell, FieldTypeIcon } from './BitableCells'

export interface BitableRecordSidePeekProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId: string
  record: BitableRecord | null
  fields: BitableField[]
  canEdit: boolean
  usersById: Record<string, DirectoryUserCard>
  onRegisterUsers?: (users: DirectoryUserCard[]) => void
  onResolveUserIds?: (ids: string[]) => void
  relationRecordsByTable: Record<string, BitableRecord[]>
  fieldsByTable: Record<string, BitableField[]>
  onLoadRelationRecords?: (targetTableId: string) => void
  onPatchCell: (record: BitableRecord, fieldId: string, value: unknown) => Promise<void>
  onDeleteRecord: (record: BitableRecord) => Promise<boolean | void>
  onRecordDocSaved: (recordId: string, doc: BitableRecordDoc) => void
  onAppendSelectOption?: (field: BitableField, opt: BitableSelectOption) => Promise<void>
}

export function BitableRecordSidePeek({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  record,
  fields,
  canEdit,
  usersById,
  onRegisterUsers,
  onResolveUserIds,
  relationRecordsByTable,
  fieldsByTable,
  onLoadRelationRecords,
  onPatchCell,
  onDeleteRecord,
  onRecordDocSaved,
  onAppendSelectOption,
}: BitableRecordSidePeekProps) {
  const { t, i18n } = useTranslation('kanri')
  const [showEmptyFields, setShowEmptyFields] = useState(true)
  const [docLoading, setDocLoading] = useState(false)
  const [docSaveState, setDocSaveState] = useState<'idle' | 'saving' | 'saved'>('idle')
  const [comments, setComments] = useState<BitableRecordComment[]>([])
  const [commentsLoading, setCommentsLoading] = useState(false)
  const [commentBody, setCommentBody] = useState('')
  const [submittingComment, setSubmittingComment] = useState(false)

  const saveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pendingDocRef = useRef<{
    record: BitableRecord
    docJson: Record<string, unknown>
    plainText: string
  } | null>(null)
  const hydratedRecordIdRef = useRef<string | null>(null)
  const activeRecordRef = useRef<BitableRecord | null>(record)
  activeRecordRef.current = record
  const sheetContentRef = useRef<HTMLDivElement | null>(null)

  const primaryField = useMemo(() => fields.find((f) => f.primary) ?? fields[0], [fields])
  const titleText = record
    ? getRecordTitle(record, fields, t('tablesSheets.common.untitled'))
    : ''
  const rawPrimaryValue =
    record && primaryField ? String(record.cells[primaryField.fieldId] ?? '') : ''
  const [titleDraft, setTitleDraft] = useState(rawPrimaryValue)
  const titleDraftRef = useRef(titleDraft)
  titleDraftRef.current = titleDraft

  useEffect(() => {
    setTitleDraft(rawPrimaryValue)
  }, [rawPrimaryValue, record?.recordId])

  const commitTitleDraft = useCallback(() => {
    const rec = activeRecordRef.current
    if (!rec || !primaryField || !canEdit) return
    const next = titleDraftRef.current.trim()
    const current = String(rec.cells[primaryField.fieldId] ?? '')
    if (next !== current) {
      void onPatchCell(rec, primaryField.fieldId, next || null)
    }
  }, [primaryField, canEdit, onPatchCell])

  const persistDocForRecord = useCallback(
    async (rec: BitableRecord, docJson: Record<string, unknown>, plainText: string) => {
      if (!canEdit) return
      setDocSaveState('saving')
      try {
        const saved = await saveBitableRecordDoc(spaceId, nodeId, rec.tableId, rec.recordId, {
          docJson,
          plainText,
        })
        onRecordDocSaved(rec.recordId, saved)
        if (activeRecordRef.current?.recordId === rec.recordId) {
          setDocSaveState('saved')
        }
      } catch (err) {
        if (activeRecordRef.current?.recordId === rec.recordId) {
          setDocSaveState('idle')
        }
        toast.error(mapApiError(err).message)
      }
    },
    [spaceId, nodeId, canEdit, onRecordDocSaved],
  )

  const flushPendingDoc = useCallback(() => {
    if (saveTimerRef.current) {
      clearTimeout(saveTimerRef.current)
      saveTimerRef.current = null
    }
    const pending = pendingDocRef.current
    if (!pending) return
    pendingDocRef.current = null
    void persistDocForRecord(pending.record, pending.docJson, pending.plainText)
  }, [persistDocForRecord])

  const editor = useEditor({
    immediatelyRender: false,
    editable: canEdit,
    extensions: [
      StarterKit,
      Placeholder.configure({
        placeholder: t('tablesSheets.sidePeek.docPlaceholder'),
      }),
      TaskList,
      TaskItem.configure({ nested: true }),
      Highlight,
      TipTapLink.configure({ openOnClick: true }),
    ],
    content: { type: 'doc', content: [] },
    editorProps: {
      attributes: {
        class:
          'prose prose-sm dark:prose-invert max-w-none min-h-[180px] px-4 py-3 text-sm focus:outline-none [&_ul[data-type="taskList"]]:list-none [&_ul[data-type="taskList"]]:pl-0 [&_li]:my-0.5',
      },
    },
    onUpdate: ({ editor: ed }) => {
      const rec = activeRecordRef.current
      if (!rec || !canEdit || hydratedRecordIdRef.current !== rec.recordId) return
      const docJson = ed.getJSON() as Record<string, unknown>
      const plainText = ed.getText({ blockSeparator: '\n' })
      pendingDocRef.current = { record: rec, docJson, plainText }
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
      setDocSaveState('saving')
      saveTimerRef.current = setTimeout(() => {
        saveTimerRef.current = null
        const pending = pendingDocRef.current
        if (!pending) return
        pendingDocRef.current = null
        void persistDocForRecord(pending.record, pending.docJson, pending.plainText)
      }, 800)
    },
  })

  useEffect(() => {
    editor?.setEditable(canEdit)
  }, [editor, canEdit])

  // Load record rich document + comments whenever opened or switched
  useEffect(() => {
    if (!open || !record) return
    const ctrl = new AbortController()
    hydratedRecordIdRef.current = null
    setDocSaveState('idle')
    setDocLoading(true)
    setCommentsLoading(true)

    void Promise.all([
      getBitableRecordDoc(spaceId, nodeId, record.tableId, record.recordId, ctrl.signal)
        .then((doc) => {
          if (ctrl.signal.aborted) return
          const content =
            doc.docJson && typeof doc.docJson === 'object' && 'type' in doc.docJson
              ? doc.docJson
              : { type: 'doc', content: [] }
          editor?.commands.setContent(content, { emitUpdate: false })
          hydratedRecordIdRef.current = record.recordId
        })
        .catch(() => {
          if (!ctrl.signal.aborted) {
            editor?.commands.setContent({ type: 'doc', content: [] }, { emitUpdate: false })
            hydratedRecordIdRef.current = record.recordId
          }
        })
        .finally(() => {
          if (!ctrl.signal.aborted) setDocLoading(false)
        }),
      listBitableRecordComments(spaceId, nodeId, record.tableId, record.recordId, ctrl.signal)
        .then((list) => {
          if (ctrl.signal.aborted) return
          setComments(list)
          const authorIds = list.map((c) => c.authorAccountId).filter(Boolean)
          if (authorIds.length > 0) onResolveUserIds?.(authorIds)
        })
        .catch(() => {
          if (!ctrl.signal.aborted) setComments([])
        })
        .finally(() => {
          if (!ctrl.signal.aborted) setCommentsLoading(false)
        }),
    ])

    return () => {
      ctrl.abort()
      flushPendingDoc()
    }
  }, [open, record?.recordId, record?.tableId, spaceId, nodeId, editor, onResolveUserIds, flushPendingDoc])

  const visiblePropertyFields = useMemo(() => {
    if (!record) return []
    const nonPrimary = fields.filter((f) => f.fieldId !== primaryField?.fieldId)
    if (showEmptyFields) return nonPrimary
    return nonPrimary.filter((f) => {
      const val = getRecordFieldValue(record, f)
      if (val === null || val === undefined || val === '') return false
      if (Array.isArray(val) && val.length === 0) return false
      return true
    })
  }, [fields, primaryField, record, showEmptyFields])

  const handleSubmitComment = async (e?: FormEvent) => {
    e?.preventDefault()
    const body = commentBody.trim()
    if (!body || !record || submittingComment) return
    setSubmittingComment(true)
    try {
      const created = await addBitableRecordComment(
        spaceId,
        nodeId,
        record.tableId,
        record.recordId,
        body,
      )
      setComments((prev) => [...prev, created])
      setCommentBody('')
      if (created.authorAccountId) onResolveUserIds?.([created.authorAccountId])
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmittingComment(false)
    }
  }

  const handleSheetOpenChange = useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen) {
        // Blur any focused inline cell input inside SidePeek so its onBlur commits before unmount
        if (typeof document !== 'undefined') {
          const activeEl = document.activeElement as HTMLElement | null
          if (activeEl && sheetContentRef.current?.contains(activeEl)) {
            activeEl.blur()
          }
        }
        commitTitleDraft()
        flushPendingDoc()
      }
      onOpenChange(nextOpen)
    },
    [commitTitleDraft, flushPendingDoc, onOpenChange],
  )

  return (
    <Sheet open={open} onOpenChange={handleSheetOpenChange}>
      <SheetContent
        ref={sheetContentRef}
        side="right"
        className="w-[95vw] max-w-2xl p-0 sm:max-w-3xl"
        data-testid="bitable-record-side-peek"
      >
        {record && (
          <div className="flex h-full flex-col overflow-hidden">
            {/* Header */}
            <SheetHeader className="shrink-0 space-y-2 border-b px-6 py-4 pr-12">
              <div className="flex items-center gap-2">
                <Badge variant="secondary" className="font-mono text-[10px]">
                  {t('tablesSheets.sidePeek.version', { version: record.version })}
                </Badge>
                <span className="text-xs text-muted-foreground">
                  {t('tablesSheets.sidePeek.updatedAt')}{' '}
                  {formatRelativeTime(record.updatedAt, i18n.language)}
                </span>
                {canEdit && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={async () => {
                      const deleted = await onDeleteRecord(record)
                      if (deleted !== false) {
                        pendingDocRef.current = null
                        if (saveTimerRef.current) {
                          clearTimeout(saveTimerRef.current)
                          saveTimerRef.current = null
                        }
                        onOpenChange(false)
                      }
                    }}
                    className="ml-auto h-7 gap-1 text-xs text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                  >
                    <Trash2 className="size-3.5" />
                    {t('tablesSheets.sidePeek.deleteRecord')}
                  </Button>
                )}
              </div>

              {primaryField && canEdit ? (
                <Input
                  value={titleDraft}
                  placeholder={t('tablesSheets.common.untitled')}
                  onChange={(e) => setTitleDraft(e.target.value)}
                  onBlur={commitTitleDraft}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                      ;(e.target as HTMLInputElement).blur()
                    }
                  }}
                  className="h-auto border-transparent bg-transparent px-0 text-xl font-semibold shadow-none focus-visible:border-input focus-visible:bg-background focus-visible:px-2"
                />
              ) : (
                <SheetTitle className="text-xl">{titleText}</SheetTitle>
              )}
              <SheetDescription className="sr-only">
                {t('tablesSheets.sidePeek.title')}
              </SheetDescription>
            </SheetHeader>

            {/* Scrollable Body: Top Properties + Bottom Rich Doc & Comments */}
            <div className="min-h-0 flex-1 space-y-6 overflow-y-auto px-6 py-5">
              {/* Top Half: Structured 21-Field Properties */}
              <section className="space-y-3">
                <div className="flex items-center justify-between">
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                    {t('tablesSheets.sidePeek.propertiesSection')}
                  </h3>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() => setShowEmptyFields((v) => !v)}
                    className="h-7 gap-1.5 text-xs text-muted-foreground"
                  >
                    {showEmptyFields ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                    {showEmptyFields
                      ? t('tablesSheets.sidePeek.hideEmptyFields')
                      : t('tablesSheets.sidePeek.showEmptyFields')}
                  </Button>
                </div>

                <div className="divide-y rounded-xl border bg-card">
                  {visiblePropertyFields.map((field) => {
                    const targetTableId =
                      field.type === 'relation' && typeof field.config?.targetTableId === 'string'
                        ? field.config.targetTableId
                        : ''
                    return (
                      <div
                        key={field.fieldId}
                        className="grid grid-cols-[150px_1fr] items-center gap-2 px-3 py-1.5 sm:grid-cols-[180px_1fr]"
                      >
                        <div className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
                          <FieldTypeIcon type={field.type} className="size-3.5 shrink-0" />
                          <span className="truncate font-medium">{field.name}</span>
                        </div>
                        <div className="min-h-[34px] rounded-md transition-colors hover:bg-muted/40">
                          <BitableCell
                            field={field}
                            record={record}
                            canEdit={canEdit}
                            usersById={usersById}
                            onRegisterUsers={onRegisterUsers}
                            relationRecords={
                              targetTableId ? relationRecordsByTable[targetTableId] : undefined
                            }
                            relationFields={
                              targetTableId ? fieldsByTable[targetTableId] : undefined
                            }
                            onLoadRelationRecords={onLoadRelationRecords}
                            onCommit={(nextVal) => onPatchCell(record, field.fieldId, nextVal)}
                            onAppendSelectOption={onAppendSelectOption}
                          />
                        </div>
                      </div>
                    )
                  })}
                  <div className="flex items-center justify-between px-3 py-2 text-[11px] text-muted-foreground">
                    <span>
                      {t('tablesSheets.sidePeek.createdAt')}:{' '}
                      {formatDateTime(record.createdAt, i18n.language)}
                    </span>
                    <span className="font-mono">{record.recordId}</span>
                  </div>
                </div>
              </section>

              <Separator />

              {/* Bottom Half Part 1: Collaborative Rich Document Body (TipTap) */}
              <section className="space-y-2.5" data-testid="bitable-record-doc-section">
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <FileText className="size-4 text-primary" />
                    <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                      {t('tablesSheets.sidePeek.docSection')}
                    </h3>
                  </div>
                  <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                    {docSaveState === 'saving' && (
                      <>
                        <Loader2 className="size-3 animate-spin" />
                        <span>{t('tablesSheets.sidePeek.docSaving')}</span>
                      </>
                    )}
                    {docSaveState === 'saved' && (
                      <>
                        <Check className="size-3.5 text-emerald-500" />
                        <span className="text-emerald-600 dark:text-emerald-400">
                          {t('tablesSheets.sidePeek.docSaved')}
                        </span>
                      </>
                    )}
                  </div>
                </div>

                <div className="overflow-hidden rounded-xl border bg-card">
                  {canEdit && editor && (
                    <div className="flex flex-wrap items-center gap-0.5 border-b bg-muted/35 px-2 py-1">
                      <ToolbarBtn
                        active={editor.isActive('bold')}
                        label={t('tablesSheets.sidePeek.toolbar.bold')}
                        onClick={() => editor.chain().focus().toggleBold().run()}
                      >
                        <Bold className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('italic')}
                        label={t('tablesSheets.sidePeek.toolbar.italic')}
                        onClick={() => editor.chain().focus().toggleItalic().run()}
                      >
                        <Italic className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('strike')}
                        label={t('tablesSheets.sidePeek.toolbar.strike')}
                        onClick={() => editor.chain().focus().toggleStrike().run()}
                      >
                        <Strikethrough className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('code')}
                        label={t('tablesSheets.sidePeek.toolbar.code')}
                        onClick={() => editor.chain().focus().toggleCode().run()}
                      >
                        <Code className="size-3.5" />
                      </ToolbarBtn>
                      <div className="mx-1 h-4 w-px bg-border" />
                      <ToolbarBtn
                        active={editor.isActive('heading', { level: 2 })}
                        label={t('tablesSheets.sidePeek.toolbar.h2')}
                        onClick={() => editor.chain().focus().toggleHeading({ level: 2 }).run()}
                      >
                        <Heading2 className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('heading', { level: 3 })}
                        label={t('tablesSheets.sidePeek.toolbar.h3')}
                        onClick={() => editor.chain().focus().toggleHeading({ level: 3 }).run()}
                      >
                        <Heading3 className="size-3.5" />
                      </ToolbarBtn>
                      <div className="mx-1 h-4 w-px bg-border" />
                      <ToolbarBtn
                        active={editor.isActive('bulletList')}
                        label={t('tablesSheets.sidePeek.toolbar.bulletList')}
                        onClick={() => editor.chain().focus().toggleBulletList().run()}
                      >
                        <List className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('orderedList')}
                        label={t('tablesSheets.sidePeek.toolbar.orderedList')}
                        onClick={() => editor.chain().focus().toggleOrderedList().run()}
                      >
                        <ListOrdered className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('taskList')}
                        label={t('tablesSheets.sidePeek.toolbar.taskList')}
                        onClick={() => editor.chain().focus().toggleTaskList().run()}
                      >
                        <ListChecks className="size-3.5" />
                      </ToolbarBtn>
                      <ToolbarBtn
                        active={editor.isActive('blockquote')}
                        label={t('tablesSheets.sidePeek.toolbar.quote')}
                        onClick={() => editor.chain().focus().toggleBlockquote().run()}
                      >
                        <Quote className="size-3.5" />
                      </ToolbarBtn>
                    </div>
                  )}

                  {docLoading ? (
                    <div className="flex items-center justify-center py-12">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  ) : (
                    <EditorContent editor={editor} />
                  )}
                </div>
              </section>

              <Separator />

              {/* Bottom Half Part 2: Record Comments */}
              <section className="space-y-3 pb-4" data-testid="bitable-record-comments-section">
                <div className="flex items-center gap-2">
                  <MessageSquare className="size-4 text-primary" />
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                    {t('tablesSheets.sidePeek.commentsSection')}
                  </h3>
                  <Badge variant="secondary" className="tabular-nums text-[10px]">
                    {comments.length}
                  </Badge>
                </div>

                {commentsLoading ? (
                  <div className="flex justify-center py-6">
                    <Loader2 className="size-4 animate-spin text-muted-foreground" />
                  </div>
                ) : comments.length === 0 ? (
                  <p className="rounded-xl border border-dashed py-6 text-center text-xs text-muted-foreground">
                    {t('tablesSheets.sidePeek.noComments')}
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {comments.map((c) => {
                      const card = usersById[c.authorAccountId]
                      const authorName = getUserDisplayName(c.authorAccountId, usersById)
                      return (
                        <div key={c.commentId} className="flex gap-2.5 rounded-xl border bg-card p-3">
                          <Avatar className="size-7 shrink-0">
                            {card?.avatar && (
                              <AvatarImage src={resolveApiUrl(card.avatar)} alt={authorName} />
                            )}
                            <AvatarFallback className="text-[10px]">
                              {authorName.slice(0, 2).toUpperCase()}
                            </AvatarFallback>
                          </Avatar>
                          <div className="min-w-0 flex-1 space-y-1">
                            <div className="flex items-center justify-between gap-2 text-xs">
                              <span className="font-medium text-foreground">{authorName}</span>
                              <span className="text-[11px] text-muted-foreground">
                                {formatRelativeTime(c.createdAt, i18n.language)}
                              </span>
                            </div>
                            <p className="whitespace-pre-wrap text-sm text-foreground/90">{c.body}</p>
                          </div>
                        </div>
                      )
                    })}
                  </div>
                )}

                <form onSubmit={(e) => void handleSubmitComment(e)} className="space-y-2">
                  <Textarea
                    value={commentBody}
                    onChange={(e) => setCommentBody(e.target.value)}
                    onKeyDown={(e) => {
                      if (
                        (e.metaKey || e.ctrlKey) &&
                        e.key === 'Enter' &&
                        !e.nativeEvent.isComposing
                      ) {
                        e.preventDefault()
                        void handleSubmitComment()
                      }
                    }}
                    rows={2}
                    placeholder={t('tablesSheets.sidePeek.commentPlaceholder')}
                    className="resize-none text-sm"
                  />
                  <div className="flex justify-end">
                    <Button
                      type="submit"
                      size="sm"
                      disabled={submittingComment || !commentBody.trim()}
                      className="h-8 gap-1.5 text-xs"
                    >
                      {submittingComment ? (
                        <Loader2 className="size-3.5 animate-spin" />
                      ) : (
                        <Send className="size-3.5" />
                      )}
                      {t('tablesSheets.sidePeek.sendComment')}
                    </Button>
                  </div>
                </form>
              </section>
            </div>
          </div>
        )}
      </SheetContent>
    </Sheet>
  )
}

function ToolbarBtn({
  active,
  label,
  onClick,
  children,
}: {
  active: boolean
  label: string
  onClick: () => void
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={label}
      aria-label={label}
      className={cn(
        'inline-flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-background hover:text-foreground',
        active && 'bg-background text-primary shadow-2xs',
      )}
    >
      {children}
    </button>
  )
}
