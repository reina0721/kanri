import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import {
  createTask,
  deleteTask,
  listMyTasks,
  updateTask,
  type CollabTask,
} from '@/lib/api/tasks'
import { formatRelativeTime } from '@/lib/dateLocale'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import {
  Calendar,
  CheckCircle2,
  FileText,
  Loader2,
  Plus,
  Trash2,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

type TaskTab = 'assigned' | 'created' | 'done'

export function TasksCenterView() {
  const { t, i18n } = useTranslation('kanri')
  const [tab, setTab] = useState<TaskTab>('assigned')
  const [tasks, setTasks] = useState<CollabTask[]>([])
  const [loading, setLoading] = useState(true)
  const [title, setTitle] = useState('')
  const [priority, setPriority] = useState<'p0' | 'p1' | 'p2' | 'normal'>('normal')
  const [dueDate, setDueDate] = useState('')
  const [creating, setCreating] = useState(false)

  const loadTasks = useCallback(async () => {
    setLoading(true)
    try {
      const res = await listMyTasks({
        scope: tab === 'created' ? 'created' : tab === 'assigned' ? 'assigned' : 'all',
        status: tab === 'done' ? 'done' : 'open',
      })
      setTasks(Array.isArray(res) ? res : [])
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [tab, t])

  useEffect(() => {
    void loadTasks()
  }, [loadTasks])

  useEffect(() => {
    return subscribeRealtimeEventType(/^doc\.task\.toggled$/i, () => {
      void loadTasks()
    })
  }, [loadTasks])

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    const clean = title.trim()
    if (!clean) return
    setCreating(true)
    try {
      const created = await createTask({
        title: clean,
        priority,
        dueAt: dueDate || undefined,
      })
      setTitle('')
      setDueDate('')
      if (tab !== 'done') {
        setTasks((prev) => [created, ...prev])
      }
      toast.success(t('feishuTasks.createdToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  const handleToggleStatus = async (task: CollabTask) => {
    const nextStatus = task.status === 'done' ? 'open' : 'done'
    const snapshot = tasks
    setTasks((prev) => prev.filter((item) => item.taskId !== task.taskId))
    try {
      await updateTask(task.taskId, { status: nextStatus })
      toast.success(
        nextStatus === 'done' ? t('feishuTasks.completedToast') : t('feishuTasks.reopenedToast'),
      )
    } catch (err) {
      setTasks(snapshot)
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleDelete = async (taskId: string) => {
    try {
      await deleteTask(taskId)
      setTasks((prev) => prev.filter((item) => item.taskId !== taskId))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const priorityTone: Record<string, string> = {
    p0: 'bg-rose-500/12 text-rose-700 dark:text-rose-300',
    p1: 'bg-amber-500/12 text-amber-700 dark:text-amber-300',
    p2: 'bg-blue-500/12 text-blue-700 dark:text-blue-300',
    normal: 'bg-muted text-muted-foreground',
  }

  return (
    <div className="mx-auto w-full max-w-4xl space-y-6 px-4 py-6 sm:px-8" data-testid="tasks-center-view">
      <div className="border-b pb-4">
        <h1 className="text-2xl font-semibold tracking-tight">{t('feishuTasks.title')}</h1>
        <p className="text-sm text-muted-foreground">{t('feishuTasks.subtitle')}</p>
      </div>

      {/* Quick Inline Task Creation */}
      <form
        onSubmit={(e) => void handleCreate(e)}
        className="flex flex-wrap items-center gap-2 rounded-xl border bg-card p-3 shadow-xs"
      >
        <Input
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder={t('feishuTasks.quickAddPlaceholder')}
          className="h-9 flex-1 min-w-[200px]"
          data-testid="tasks-quick-add-input"
        />
        <select
          value={priority}
          onChange={(e) => setPriority(e.target.value as 'p0' | 'p1' | 'p2' | 'normal')}
          aria-label={t('feishuTasks.priorityLabel')}
          className="h-9 rounded-md border border-input bg-background px-2.5 text-xs"
        >
          <option value="normal">Normal</option>
          <option value="p0">P0</option>
          <option value="p1">P1</option>
          <option value="p2">P2</option>
        </select>
        <Input
          type="date"
          value={dueDate}
          onChange={(e) => setDueDate(e.target.value)}
          className="h-9 w-36 text-xs"
        />
        <Button type="submit" size="sm" disabled={creating || !title.trim()} className="h-9 gap-1.5">
          {creating ? <Loader2 className="size-3.5 animate-spin" /> : <Plus className="size-3.5" />}
          {t('common.create')}
        </Button>
      </form>

      {/* Filter Tabs */}
      <div className="flex items-center gap-1.5">
        {(['assigned', 'created', 'done'] as TaskTab[]).map((id) => (
          <button
            key={id}
            type="button"
            onClick={() => setTab(id)}
            data-testid={`tasks-tab-${id}`}
            className={`rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors ${
              tab === id
                ? 'bg-primary text-primary-foreground'
                : 'bg-muted/70 text-muted-foreground hover:text-foreground'
            }`}
          >
            {t(`feishuTasks.tab.${id}`)}
          </button>
        ))}
      </div>

      {loading ? (
        <div className="flex justify-center py-14 text-muted-foreground">
          <Loader2 className="size-6 animate-spin" />
        </div>
      ) : tasks.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-2xl border border-dashed py-14 text-center">
          <CheckCircle2 className="size-9 text-primary/40" />
          <p className="text-sm font-medium">{t('feishuTasks.emptyTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('feishuTasks.emptyDesc')}</p>
        </div>
      ) : (
        <div className="divide-y rounded-xl border bg-card">
          {tasks.map((tsk) => (
            <div
              key={tsk.taskId}
              className="group flex items-center justify-between gap-3 px-4 py-3 hover:bg-muted/30"
              data-testid={`task-row-${tsk.taskId}`}
            >
              <div className="flex min-w-0 items-center gap-3">
                <Checkbox
                  checked={tsk.status === 'done'}
                  onCheckedChange={() => void handleToggleStatus(tsk)}
                />
                <div className="min-w-0 space-y-0.5">
                  <p
                    className={`truncate text-sm font-medium ${
                      tsk.status === 'done' ? 'line-through text-muted-foreground' : 'text-foreground'
                    }`}
                  >
                    {tsk.title}
                  </p>
                  <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
                    {tsk.priority !== 'normal' && (
                      <span className={`rounded px-1.5 py-0.2 font-semibold uppercase ${priorityTone[tsk.priority]}`}>
                        {tsk.priority}
                      </span>
                    )}
                    {tsk.dueAt && (
                      <span className="inline-flex items-center gap-1">
                        <Calendar className="size-3" />
                        {tsk.dueAt.slice(0, 10)}
                      </span>
                    )}
                    {tsk.sourceSpaceId && tsk.sourceNodeId && (
                      <Link
                        to={`/s/${tsk.sourceSpaceId}/node/${tsk.sourceNodeId}`}
                        className="inline-flex items-center gap-1 text-primary hover:underline"
                      >
                        <FileText className="size-3" />
                        {t('feishuTasks.openSourceDoc')}
                      </Link>
                    )}
                    <span>{formatRelativeTime(tsk.updatedAt, i18n.language)}</span>
                  </div>
                </div>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                onClick={() => void handleDelete(tsk.taskId)}
                className="h-7 w-7 opacity-0 transition-opacity group-hover:opacity-100 text-destructive hover:text-destructive"
                aria-label={t('common.delete')}
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
